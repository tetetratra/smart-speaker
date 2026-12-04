package brain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type lightTool struct{ calls []map[string]any }

func (l *lightTool) Name() string { return "switchbot_execute_scene" }
func (l *lightTool) Run(_ context.Context, args map[string]any) (map[string]any, error) {
	l.calls = append(l.calls, args)
	return map[string]any{"ok": true}, nil
}

type fakeAPI struct {
	mu       sync.Mutex
	payloads []map[string]any
	replies  []string
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var payload map[string]any
	_ = json.NewDecoder(r.Body).Decode(&payload)
	f.payloads = append(f.payloads, payload)
	reply := f.replies[0]
	f.replies = f.replies[1:]
	_, _ = w.Write([]byte(reply))
}

func testStage(t *testing.T, api *fakeAPI, tool tools.Handler) *stage {
	t.Helper()
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := history.Append(types.ConversationRecord{ID: "1", Role: types.RoleUser, Text: "電気消して", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	memories, err := memory.NewStore(filepath.Join(t.TempDir(), "memories.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := memories.Upsert(memory.UpsertInput{Content: "寝室の照明はシーン名『消灯』"}); err != nil {
		t.Fatal(err)
	}
	gen := generation.NewStore()
	gen.Next()
	return &stage{node: &graph.Stage{Downstream: make(chan types.Event, 20)}, cfg: Config{APIKey: "local-test", Endpoint: server.URL, Client: server.Client(),
		Model: "brain-model", ReasoningEffort: "low",
		Instructions: "頭脳AIの指示", Tools: func() []any { return []any{map[string]any{"type": "function", "name": "switchbot_execute_scene"}} },
		Executor: execution.New(map[string]tools.Handler{"switchbot_execute_scene": tool}), History: history, Memory: memories, Generation: gen}}
}

func records(s *stage) []types.ConversationInput {
	var got []types.ConversationInput
	for len(s.node.Downstream) > 0 {
		got = append(got, (<-s.node.Downstream).(types.EventConversationInput).ConversationInput)
	}
	return got
}

// ツールを呼んで結果を次の呼び出しに戻し、最後に話す内容を記録として返す。ツールの記録は画面に出す。
func TestThinkCallsToolsAndReturnsAnswer(t *testing.T) {
	api := &fakeAPI{replies: []string{
		`{"id":"resp_1","output":[{"type":"reasoning","id":"rs_1"},{"type":"function_call","call_id":"call1","name":"switchbot_execute_scene","arguments":"{\"scene\":\"消灯\"}"}]}`,
		`{"output":[{"type":"message","content":[{"type":"output_text","text":"寝室の電気を消したよ。"}]}]}`,
	}}
	tool := &lightTool{}
	s := testStage(t, api, tool)
	s.think(context.Background(), context.Background(), types.BrainRequest{RequestID: "req1", GenerationID: s.cfg.Generation.Current()})
	if len(tool.calls) != 1 || tool.calls[0]["scene"] != "消灯" {
		t.Fatal(tool.calls)
	}
	got := records(s)
	if len(got) != 2 {
		t.Fatal(got)
	}
	if call := got[0]; call.Record.Role != types.RoleTool || call.Record.CallID != "call1" || call.UserAlreadyKnows || !call.ModelAlreadyKnows {
		t.Fatal(call)
	}
	answer := got[1]
	if answer.Record.Source != types.BrainSource || answer.Record.Text != "寝室の電気を消したよ。" || answer.Record.Metadata[types.BrainRequestMetadataKey] != "req1" || !answer.UserAlreadyKnows {
		t.Fatal(answer)
	}
	first := api.payloads[0]
	if first["model"] != "brain-model" || first["reasoning"].(map[string]any)["effort"] != "low" || first["store"] != true || first["previous_response_id"] != nil {
		t.Fatal(first)
	}
	prompt := promptText(first)
	if !strings.Contains(prompt, "電気消して") || !strings.Contains(prompt, "寝室の照明はシーン名『消灯』") {
		t.Fatal("履歴と長期メモリを渡していません", prompt)
	}
	// 毎回変わる日時は、キャッシュを崩さないよう指示ではなく入力の末尾に置く。
	if first["instructions"] != "頭脳AIの指示" || !strings.Contains(prompt[strings.Index(prompt, "## 依頼"):], "## 現在の日時") {
		t.Fatal("日時の置き場所が違います", first["instructions"])
	}
	var names []string
	for _, tool := range first["tools"].([]any) {
		m := tool.(map[string]any)
		names = append(names, m["type"].(string)+":"+func() string { s, _ := m["name"].(string); return s }())
	}
	if strings.Join(names, ",") != "function:switchbot_execute_scene,web_search:" {
		t.Fatal("組み込みの web_search を渡していません", names)
	}
	// 2回目は、1回目の応答の続きとして、関数の結果だけを送る（組み込みの Web 検索の内容を引き継ぐため）。
	second := api.payloads[1]
	input := second["input"].([]any)
	if second["previous_response_id"] != "resp_1" || len(input) != 1 || input[0].(map[string]any)["type"] != "function_call_output" || input[0].(map[string]any)["call_id"] != "call1" {
		t.Fatal(second)
	}
}

// promptText は、入力の最初のメッセージの文章をつなげて返す。
func promptText(payload map[string]any) string {
	var text strings.Builder
	for _, part := range payload["input"].([]any)[0].(map[string]any)["content"].([]any) {
		text.WriteString(part.(map[string]any)["text"].(string))
	}
	return text.String()
}

// 長期メモリの末尾に12時間もつ境目を、履歴に30分の境目を置く。前回の履歴で始まるときは、前回の末尾と今回の末尾の2か所に置き、毎回変わる依頼と日時には置かない。
func TestPromptPutsCacheBreakpointsAtMemoryAndHistoryEnds(t *testing.T) {
	s := testStage(t, &fakeAPI{}, &lightTool{})
	parts := func() []map[string]any {
		var m map[string]any
		_ = json.Unmarshal(s.prompt(false), &m)
		var out []map[string]any
		for _, part := range m["content"].([]any) {
			out = append(out, part.(map[string]any))
		}
		return out
	}
	// ttls は、各区切りの境目の TTL を並べる。境目がなければ "-"、TTL の指定がなければ ""（リクエストの 30m に従う）。
	ttls := func(parts []map[string]any) string {
		var out []string
		for _, part := range parts {
			breakpoint, ok := part["prompt_cache_breakpoint"].(map[string]any)
			if !ok {
				out = append(out, "-")
				continue
			}
			ttl, _ := breakpoint["ttl"].(string)
			out = append(out, ttl)
		}
		return strings.Join(out, ",")
	}
	first := parts()
	if ttls(first) != "12h,,-" || !strings.Contains(first[0]["text"].(string), "消灯") || strings.Contains(first[0]["text"].(string), "電気消して") ||
		!strings.Contains(first[2]["text"].(string), "## 現在の日時") {
		t.Fatal(first)
	}
	if err := s.cfg.History.Append(types.ConversationRecord{ID: "2", Role: types.RoleUser, Text: "ありがとう", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	second := parts()
	if ttls(second) != "12h,,,-" || second[0]["text"] != first[0]["text"] || second[1]["text"] != first[1]["text"] || !strings.Contains(second[2]["text"].(string), "ありがとう") {
		t.Fatal(second)
	}
}

// 何も出力しなくても黙らず、短く締める内容を返す。失敗したら、そのことを伝える内容を返す。
func TestThinkReportsNothingToSayAndFailure(t *testing.T) {
	api := &fakeAPI{replies: []string{`{"output":[]}`, `broken`}}
	s := testStage(t, api, &lightTool{})
	s.think(context.Background(), context.Background(), types.BrainRequest{RequestID: "empty"})
	empty := records(s)[0]
	if empty.Record.Text != nothingToSayText || api.payloads[0]["model"] != "brain-model" {
		t.Fatal(empty)
	}
	s.think(context.Background(), context.Background(), types.BrainRequest{RequestID: "failed"})
	failed := records(s)[0]
	if failed.Record.Text != failedText {
		t.Fatal(failed)
	}
}

// ユーザーが話し足して世代が進んだら、次の API 呼び出しをせずにやめ、打ち切ったことを返す。呼んだツールの記録は残す。
func TestThinkStopsWhenGenerationAdvances(t *testing.T) {
	api := &fakeAPI{replies: []string{
		`{"output":[{"type":"function_call","call_id":"call1","name":"switchbot_execute_scene","arguments":"{}"}]}`,
	}}
	tool := &lightTool{}
	s := testStage(t, api, tool)
	gen := s.cfg.Generation.Current()
	s.cfg.Executor = execution.New(map[string]tools.Handler{"switchbot_execute_scene": advancing{tool: tool, gen: s.cfg.Generation}})
	s.think(context.Background(), context.Background(), types.BrainRequest{RequestID: "req1", GenerationID: gen})
	got := records(s)
	if len(api.payloads) != 1 || len(got) != 2 || got[0].Record.Role != types.RoleTool || got[1].Record.Text != abortedText {
		t.Fatal(len(api.payloads), got)
	}
}

// advancing は、実行中にユーザーが話し始めて世代が進んだことにするツール。
type advancing struct {
	tool *lightTool
	gen  *generation.Store
}

func (a advancing) Name() string { return a.tool.Name() }
func (a advancing) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	a.gen.Next()
	return a.tool.Run(ctx, args)
}

// 話す内容から、組み込みの web_search が混ぜる引用の印・出典のリンク・Markdown の強調を取り除く。
func TestSpeakableRemovesCitationsLinksAndEmphasis(t *testing.T) {
	for in, want := range map[string]string{
		"本セールは、**12月7日（月）23時59分まで**。([example.com](https://example.com/a?utm_source=openai))": "本セールは、12月7日（月）23時59分まで。",
		"在庫は変わるよ。 \ue200cite\ue202turn0search0\ue202turn1search0\ue201":                       "在庫は変わるよ。",
		"詳しくは[公式サイト](https://example.com)を見てね。https://example.com/b":                          "詳しくは公式サイトを見てね。",
	} {
		if got := speakable(in); got != want {
			t.Fatalf("%q => %q", in, got)
		}
	}
}

// チャット画面からの依頼には、Realtime を通さずに画面へ出す agent(chat) の記録で返す。リンクと Markdown は残し、引用の印だけを取り除く。
// 指示とツールは音声の依頼と同じにして、末尾の依頼の文だけをチャット用にする。
func TestChatRequestReturnsVisibleAnswer(t *testing.T) {
	api := &fakeAPI{replies: []string{
		`{"output":[{"type":"message","content":[{"type":"output_text","text":"**明日**は晴れ。[気象庁](https://www.jma.go.jp/) citeturn0search0"}]}]}`,
	}}
	s := testStage(t, api, &lightTool{})
	s.think(context.Background(), context.Background(), types.BrainRequest{RequestID: "chat1", Chat: true})
	got := records(s)
	if len(got) != 1 {
		t.Fatal(got)
	}
	answer := got[0]
	if answer.Record.Role != types.RoleAgent || answer.Record.Source != types.ChatSource || answer.UserAlreadyKnows || !answer.ModelAlreadyKnows ||
		answer.Record.Text != "**明日**は晴れ。[気象庁](https://www.jma.go.jp/)" || answer.Record.Metadata[types.BrainRequestMetadataKey] != "chat1" {
		t.Fatal(answer)
	}
	payload := api.payloads[0]
	prompt := promptText(payload)
	if !strings.Contains(prompt, chatRequestInstructions) || strings.Contains(prompt, requestInstructions) || payload["instructions"] != "頭脳AIの指示" {
		t.Fatal("依頼の文がチャット用になっていません", prompt)
	}
}

// チャット画面からの依頼で答えを用意できなかったときは、画面にそのまま出す文で返す。
func TestChatRequestReportsNothingToSayAndFailure(t *testing.T) {
	api := &fakeAPI{replies: []string{`{"output":[]}`, `broken`}}
	s := testStage(t, api, &lightTool{})
	s.think(context.Background(), context.Background(), types.BrainRequest{RequestID: "empty", Chat: true})
	if got := records(s)[0]; got.Record.Text != chatNothingText || got.Record.Source != types.ChatSource {
		t.Fatal(got)
	}
	s.think(context.Background(), context.Background(), types.BrainRequest{RequestID: "failed", Chat: true})
	if got := records(s)[0]; got.Record.Text != chatFailedText || got.Record.Source != types.ChatSource {
		t.Fatal(got)
	}
}

// blockingAPI は、応答を返さずに、release が閉じるか呼び出しが取り消されるまで待つ API。
type blockingAPI struct {
	started chan struct{}
	release chan struct{}
}

func (b *blockingAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.started <- struct{}{}
	select {
	case <-b.release:
		_, _ = w.Write([]byte(`{"output":[{"type":"message","content":[{"type":"output_text","text":"答え"}]}]}`))
	case <-r.Context().Done():
	}
}

// runStage は、依頼を受ける run を動かし、依頼を送るチャネルを返す。
func runStage(t *testing.T, api http.Handler) (*stage, chan types.Event) {
	t.Helper()
	s := testStage(t, &fakeAPI{}, &lightTool{})
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	s.cfg.Endpoint, s.cfg.Client = server.URL, server.Client()
	upstream := make(chan types.Event)
	s.node.Upstream = upstream
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return s, upstream
}

func nextRecord(t *testing.T, s *stage) types.ConversationRecord {
	t.Helper()
	select {
	case e := <-s.node.Downstream:
		return e.(types.EventConversationInput).Record
	case <-time.After(5 * time.Second):
		t.Fatal("記録が返ってきません")
		return types.ConversationRecord{}
	}
}

// チャット画面で停止されたら、API の応答を待たずにやめて「停止しました」を返す。
func TestChatRequestStopsOnCancel(t *testing.T) {
	api := &blockingAPI{started: make(chan struct{}, 1), release: make(chan struct{})}
	s, upstream := runStage(t, api)
	// テストのサーバーを閉じられるよう、最後に待たせている応答を解く。
	t.Cleanup(func() { close(api.release) })
	upstream <- types.EventBrainRequest{BrainRequest: types.BrainRequest{RequestID: "chat1", Chat: true}}
	<-api.started
	upstream <- types.EventBrainCancel{}
	if got := nextRecord(t, s); got.Text != chatStoppedText || got.Source != types.ChatSource || got.Role != types.RoleAgent {
		t.Fatal(got)
	}
}

// 停止で打ち切るのはチャット画面からの依頼だけで、音声の会話からの依頼は考え続ける。
func TestCancelDoesNotStopVoiceRequest(t *testing.T) {
	api := &blockingAPI{started: make(chan struct{}, 1), release: make(chan struct{})}
	s, upstream := runStage(t, api)
	upstream <- types.EventBrainRequest{BrainRequest: types.BrainRequest{RequestID: "voice1"}}
	<-api.started
	upstream <- types.EventBrainCancel{}
	close(api.release)
	if got := nextRecord(t, s); got.Text != "答え" || got.Source != types.BrainSource {
		t.Fatal(got)
	}
}
