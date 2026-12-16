package decision

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func testStage(t *testing.T, handler http.HandlerFunc) *stage {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := history.Append(types.ConversationRecord{ID: "1", Role: types.RoleUser, Text: "明日の天気は？", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return &stage{node: &graph.Stage{Downstream: make(chan types.Event, 10)}, cfg: Config{APIKey: "local-test", Model: "gpt-6-luna", Endpoint: server.URL, History: history, QuietAfter: 5 * time.Minute, Client: server.Client()}}
}

// 会話の履歴と今回の発話を Decisions API に渡し、選ばれた選択肢を返す。
func TestDecideSendsHistoryAndReturnsChoice(t *testing.T) {
	var payload map[string]any
	s := testStage(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local-test" {
			t.Error(r.Header)
		}
		_ = json.NewDecoder(r.Body).Decode(&payload)
		_, _ = w.Write([]byte(`{"answers":[{"type":"choice","name":"turn","choice":"delegate","confidence":0.9,"probabilities":[]}],"usage":{"input_tokens":10}}`))
	})
	got := s.decide(context.Background(), "", false)
	if got != types.DecisionDelegate {
		t.Fatal(got)
	}
	part := payload["input"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)
	if payload["model"] != "gpt-6-luna" || !strings.Contains(part["text"].(string), "明日の天気は？") || part["prompt_cache_breakpoint"] == nil {
		t.Fatal(payload)
	}
	question := payload["questions"].([]any)[0].(map[string]any)
	var values []string
	for _, c := range question["choices"].([]any) {
		values = append(values, c.(map[string]any)["value"].(string))
	}
	if question["type"] != "choice" || strings.Join(values, ",") != "respond,delegate,wait,ignore" {
		t.Fatal(question)
	}
}

// 判定に失敗したり答えを拒否されたりしたら、無言で止まらないよう頭脳AIに任せる。
func TestDecideFallsBackToStrongModel(t *testing.T) {
	for _, body := range []string{`{"answers":[{"type":"refusal","name":"turn"}]}`, `{"answers":[{"type":"choice","choice":"unknown"}]}`, `broken`} {
		s := testStage(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) })
		if got := s.decide(context.Background(), "", false); got != types.DecisionDelegate {
			t.Fatal(body, got)
		}
	}
	s := testStage(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "overloaded", http.StatusServiceUnavailable)
	})
	if got := s.decide(context.Background(), "", false); got != types.DecisionDelegate {
		t.Fatal(got)
	}
	input := (<-s.node.Downstream).(types.EventConversationInput)
	if !strings.Contains(input.Record.Error, "overloaded") || input.UserAlreadyKnows || !input.ModelAlreadyKnows {
		t.Fatal(input)
	}
}

// 判定結果は、依頼のターンと世代を付けて返す。
func TestRunReturnsDecisionForRequest(t *testing.T) {
	s := testStage(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"answers":[{"type":"choice","choice":"respond","confidence":0.9}]}`))
	})
	s.node = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event)}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go s.run(ctx)
	s.node.Upstream <- types.EventDecisionRequest{DecisionRequest: types.DecisionRequest{TurnID: "turn1", GenerationID: 3}}
	// 相手にする発話なので、判定結果の前に会話の時計を進める合図を出す。
	if e := <-s.node.Downstream; !types.Is[types.EventConversationActive](e) {
		t.Fatal(e)
	}
	got := (<-s.node.Downstream).(types.EventDecision)
	if got.TurnID != "turn1" || got.GenerationID != 3 || got.Choice != types.DecisionRespond {
		t.Fatal(got)
	}
	if s.lastActive.IsZero() {
		t.Fatal("相手にした時刻を覚えていません")
	}
}

// ignore と判定した発話では、会話の時計を進めない。独り言が続いても、時間が空いたままとして扱うため。
func TestRunDoesNotSendActiveForIgnore(t *testing.T) {
	s := testStage(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"answers":[{"type":"choice","choice":"ignore","confidence":0.9}]}`))
	})
	s.node = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event)}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go s.run(ctx)
	s.node.Upstream <- types.EventDecisionRequest{DecisionRequest: types.DecisionRequest{TurnID: "turn1"}}
	if got, ok := (<-s.node.Downstream).(types.EventDecision); !ok || got.Choice != types.DecisionIgnore {
		t.Fatal(got)
	}
	if !s.lastActive.IsZero() {
		t.Fatal("ignore で時刻を進めました")
	}
}

// 前に相手にした発話から QuietAfter 以上空いていたら、時間が空いたことを伝える1行を返す。半覚醒中は返さない。
func TestQuietLine(t *testing.T) {
	s := testStage(t, nil)
	now := time.Now()
	if got := s.quiet(now); got != "[前のやりとりから時間が空いています]" {
		t.Fatal("起動してから相手にした発話がなければ、空いているものとして扱います", got)
	}
	s.lastActive = now.Add(-4 * time.Minute)
	if got := s.quiet(now); got != "" {
		t.Fatal(got)
	}
	s.lastActive = now.Add(-12 * time.Minute)
	if got := s.quiet(now); got != "[前のやりとりから12分空いています]" {
		t.Fatal(got)
	}
	store, err := wakemode.NewStore(filepath.Join(t.TempDir(), "wake.json"), wakemode.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetRequired(true); err != nil {
		t.Fatal(err)
	}
	store.Wake()
	s.cfg.WakeMode = store
	if got := s.quiet(now); got != "" {
		t.Fatal("半覚醒中は当てはめません", got)
	}
}

// 時間が空いたことは、キャッシュの境目を置かずに会話の後ろへ足す。迷ったときは頭脳AIに任せず、応答しない。
func TestDecideIgnoresWhenQuietAndConfidenceIsLow(t *testing.T) {
	var payload map[string]any
	s := testStage(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&payload)
		_, _ = w.Write([]byte(`{"answers":[{"type":"choice","choice":"respond","confidence":0.4}]}`))
	})
	if got := s.decide(context.Background(), "[前のやりとりから時間が空いています]", false); got != types.DecisionIgnore {
		t.Fatal(got)
	}
	content := payload["input"].([]any)[0].(map[string]any)["content"].([]any)
	last := content[len(content)-1].(map[string]any)
	if last["text"] != "[前のやりとりから時間が空いています]" || last["prompt_cache_breakpoint"] != nil {
		t.Fatal(content)
	}
}

// 判定に迷っている（confidence が低い）ときは、頭脳AIに任せる。
func TestDecideUsesStrongModelWhenConfidenceIsLow(t *testing.T) {
	for _, body := range []string{
		`{"answers":[{"type":"choice","choice":"delegate","confidence":0.3}]}`,
		`{"answers":[{"type":"choice","choice":"respond","confidence":0.49}]}`,
	} {
		s := testStage(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) })
		if got := s.decide(context.Background(), "", false); got != types.DecisionDelegate {
			t.Fatal(body, got)
		}
	}
}

// キャッシュの境目は、前回の入力の末尾と今回の入力の末尾に置く。先頭が変わったら末尾にだけ置く。
func TestInputPutsCacheBreakpointAtPreviousEnd(t *testing.T) {
	s := testStage(t, nil)
	first := s.input()
	if len(first) != 1 {
		t.Fatal(first)
	}
	if err := s.cfg.History.Append(types.ConversationRecord{ID: "2", Role: types.RoleUser, Text: "ありがとう", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	second := s.input()
	if len(second) != 2 || second[0] != first[0] || !strings.Contains(second[1], "ありがとう") || strings.Contains(second[1], "明日の天気は？") {
		t.Fatal(second)
	}
	// 前回の入力で始まらない（古い履歴がメモリ化された）ときは、区切らない。
	s.previous = "別の会話"
	if third := s.input(); len(third) != 1 {
		t.Fatal(third)
	}
}

// 振り分けには、最後のセッション開始の目印より後の会話（Realtime と同じ範囲）だけを渡す。
func TestCurrentSessionStartsAfterLastMarker(t *testing.T) {
	records := []types.ConversationRecord{{ID: "old"}, {ID: "m1", Source: types.SessionStartSource}, {ID: "a"}, {ID: "m2", Source: types.SessionStartSource}, {ID: "b"}}
	if got := currentSession(records); len(got) != 1 || got[0].ID != "b" {
		t.Fatal(got)
	}
	if got := currentSession(records[:1]); len(got) != 1 {
		t.Fatal("目印がなければすべてを渡します", got)
	}
}

// 話している途中で一時停止した発話なら、そのことを伝える1行を、時間が空いたことの行のあとに足す。
func TestDecideAddsPausedNote(t *testing.T) {
	var payload map[string]any
	s := testStage(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&payload)
		_, _ = w.Write([]byte(`{"answers":[{"type":"choice","name":"turn","choice":"ignore","confidence":0.9,"probabilities":[]}]}`))
	})
	s.decide(context.Background(), "[前のやりとりから時間が空いています]", true)
	content := payload["input"].([]any)[0].(map[string]any)["content"].([]any)
	var texts []string
	for _, part := range content[1:] {
		texts = append(texts, part.(map[string]any)["text"].(string))
	}
	if strings.Join(texts, "|") != "[前のやりとりから時間が空いています]|"+pausedNote {
		t.Fatal(texts)
	}
	s.decide(context.Background(), "", false)
	if content := payload["input"].([]any)[0].(map[string]any)["content"].([]any); len(content) != 1 {
		t.Fatal("一時停止していないのに行を足しました", content)
	}
}
