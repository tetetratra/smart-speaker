package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/participants"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/plugins/claudecode"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// 投稿・ポーリング・既存の完了通知APIを通し、受付の返答の後にも同じ相手へ続報が届くことを確認する。
// SMART_SPEAKER_LIVE_HTTP_TEST=1なら頭脳AIだけを実APIに切り替える。外部作業はローカルの受け口で受け付ける。
func TestHTTPConversationPollsFollowup(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	sender, marker := "検証AI-"+uuid.NewString(), uuid.NewString()
	bridgeRequests := make(chan json.RawMessage, 2)
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/tasks" {
			t.Errorf("予期しない外部作業の呼び出し: %s %s", r.Method, r.URL.Path)
			http.Error(w, "invalid", 400)
			return
		}
		body, _ := io.ReadAll(r.Body)
		bridgeRequests <- body
		writeJSON(w, 202, map[string]any{"status": "accepted", "task_id": "probe-task", "session_id": "probe-session"})
	}))
	defer bridge.Close()
	t.Setenv("AGENT_BRIDGE_TOKEN", "probe-token")
	gw := gateway.New()
	bridgePlugin, err := claudecode.New(plugin.Deps{Deliver: gw.Deliver, Config: func(name string, value any) error {
		if name == "claudecode" {
			value.(*claudecode.Config).URL = bridge.URL
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	history, err := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	peers, err := participants.NewStore(filepath.Join(dir, "participants.json"))
	if err != nil {
		t.Fatal(err)
	}
	services := runtimeServices{AppContext: ctx, Deliver: gw.Deliver, Gateway: gw, History: history, Participants: peers, Plugins: []plugin.Plugin{bridgePlugin}}
	server, _, err := buildHTTPServer(app.Config{WebDistDir: dir}, nil, services)
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server.Handler)
	defer httpServer.Close()

	var requests atomic.Int32
	gate := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gate) }) }
	defer release()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		step := requests.Add(1)
		if step == 1 {
			select {
			case <-gate:
			case <-r.Context().Done():
				return
			}
		}
		var output []any
		if step == 1 {
			output = []any{map[string]any{"type": "function_call", "call_id": "probe-call", "name": "ask_claude_code", "arguments": `{"input":"検証作業"}`}}
		} else {
			text := "受け付けた。結果を待っている。"
			if step >= 3 {
				text = "検証完了:" + marker
			}
			var recipient any = sender
			if step >= 4 {
				recipient = nil
				text = "文字入力への返答:" + marker
			}
			reply, _ := json.Marshal(map[string]any{"recipient": recipient, "text": text})
			output = []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(reply)}}}}
		}
		writeJSON(w, 200, map[string]any{"id": "probe-response", "output": output})
	}))
	defer api.Close()
	cfg := brain.Config{APIKey: "local", Model: "local", Endpoint: api.URL, Client: api.Client()}
	if os.Getenv("SMART_SPEAKER_LIVE_HTTP_TEST") == "1" {
		actual := app.LoadConfig()
		cfg = brain.Config{APIKey: actual.APIKey, Model: actual.Brain.Model, Endpoint: actual.Brain.Endpoint, ReasoningEffort: actual.Brain.ReasoningEffort, Instructions: actual.BrainSystemPrompt}
	}
	reg := buildToolRegistry(nil, services)
	gen := generation.NewStore()
	flow, err := conversationflow.NewStage(conversationflow.Config{Generation: gen, Pause: playbackpause.NewStore()})
	if err != nil {
		t.Fatal(err)
	}
	cfg.History, cfg.Generation, cfg.Executor, cfg.Tools, cfg.Recipients = history, gen, execution.NewDynamic(reg.AIHandlers), reg.Definitions, peers.Names
	brainStage, err := brain.NewStage(cfg)
	if err != nil {
		t.Fatal(err)
	}
	spoken := make(chan types.Event, 10)
	output := &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event)}
	output.Run = func(ctx context.Context) {
		defer close(output.Downstream)
		for {
			e, ok := output.Receive(ctx)
			if !ok {
				return
			}
			// 記録係が配る参考情報用の記録は、読み上げ依頼ではない。
			if _, ok := e.(types.EventConversationInput); !ok {
				spoken <- e
			}
		}
	}
	g := graph.New()
	wireGraph(g, appStages{gateway: gw.Stage(), recorder: conversationrecorder.NewStage(conversationrecorder.Config{History: history}), flow: flow, brain: brainStage, response: output})
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { release(); cancel(); <-done; _ = g.Close() }()

	request := func(method, path string, body any, token bool) (int, []byte) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			reader = bytes.NewReader(raw)
		}
		req, _ := http.NewRequestWithContext(ctx, method, httpServer.URL+path, reader)
		if token {
			req.Header.Set("Authorization", "Bearer probe-token")
		}
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		raw, _ := io.ReadAll(response.Body)
		return response.StatusCode, raw
	}
	status, guide := request("GET", "/api/conversation/guide", nil, false)
	if status != 200 || !bytes.Contains(guide, []byte("継続して取得")) {
		t.Fatal(status, string(guide))
	}
	status, body := request("POST", "/api/conversation", map[string]string{"sender": sender, "text": "検証のためask_claude_codeで外部作業を依頼してください。今は受付だけを返し、結果が後から届いたら、その結果の文字列を省略せず返答してください。"}, false)
	if status != 202 {
		t.Fatal(status, string(body))
	}
	var receipt struct {
		AcceptedAt time.Time `json:"accepted_at"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil || receipt.AcceptedAt.IsZero() {
		t.Fatal(err, string(body))
	}
	t.Log("頭脳AIの完了を待たずPOSTが202を返しました")
	path := "/api/conversation?since=" + url.QueryEscape(receipt.AcceptedAt.Format(time.RFC3339Nano))
	release()
	poll := func(want string) []map[string]any {
		t.Helper()
		for {
			status, body := request("GET", path, nil, false)
			var response struct {
				Records []map[string]any `json:"records"`
			}
			if status != 200 || json.Unmarshal(body, &response) != nil {
				t.Fatal(status, string(body))
			}
			for _, record := range response.Records {
				if record["source"] == "brain" && record["recipient"] == sender && strings.Contains(record["text"].(string), want) {
					return response.Records
				}
			}
			select {
			case <-ctx.Done():
				t.Fatal("返答が届きません", string(body))
				return nil
			case <-time.After(30 * time.Millisecond):
			}
		}
	}
	poll("受け付")
	var task struct {
		Context json.RawMessage `json:"context"`
	}
	select {
	case body := <-bridgeRequests:
		if err := json.Unmarshal(body, &task); err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("外部処理が受け付けられません")
	}
	if !bytes.Contains(task.Context, []byte(sender)) {
		t.Fatal("後続通知へ依頼元が引き継がれません", string(task.Context))
	}
	status, body = request("POST", "/api/agent-events", map[string]any{"agent": "claude", "type": "completed", "event_id": uuid.NewString(), "task_id": "probe-task", "session_id": "probe-session", "request": "検証作業", "summary": "検証完了:" + marker, "context": task.Context}, true)
	if status != 202 {
		t.Fatal(status, string(body))
	}
	records := poll(marker)
	var replies int
	for _, record := range records {
		if record["source"] == "brain" && record["recipient"] == sender {
			replies++
		}
	}
	if replies < 2 {
		t.Fatal("受付と完了の2回の返答がありません", records)
	}
	select {
	case e := <-spoken:
		t.Fatal("外部宛ての返答を音声側へ送りました", e)
	default:
	}
	status, body = request("GET", "/api/participants", nil, false)
	if status != 200 || !bytes.Contains(body, []byte(sender)) {
		t.Fatal(status, string(body))
	}
	t.Log("同じsinceで受付と完了の2回の返答を取得し、両方とも同じ相手宛てで読み上げないことを確認しました")

	// 本人の文字入力は同じ履歴を使い、名前付きの外部相手へではなく、音声側へ返す。
	userText := "文字入力の検証です。「文字入力への返答:" + marker + "」とユーザーへ返答してください。ツールは使わないでください。"
	status, body = request("POST", "/api/conversation/user", map[string]string{"text": userText}, false)
	if status != http.StatusAccepted {
		t.Fatal(status, string(body))
	}
	select {
	case e := <-spoken:
		response, ok := e.(types.EventResponseRequest)
		if !ok || !response.Wake || !response.NewGeneration || !strings.Contains(response.Text, marker) {
			t.Fatal("本人への音声応答依頼が届きません", e)
		}
	case <-ctx.Done():
		t.Fatal("文字入力への音声応答依頼が届きません")
	}
	var found bool
	for _, record := range history.Snapshot() {
		if record.Source == types.TextInputSource && record.TextRecord().Text == userText {
			found = record.Role == types.RoleUserPost && record.Sender == ""
		}
	}
	if !found || len(peers.Names()) != 1 || peers.Names()[0] != sender {
		t.Fatal("本人の記録または外部会話相手の一覧が不正です", history.Snapshot(), peers.Names())
	}
	t.Log("本人の文字入力が共有履歴に入り、半覚醒を伴う音声応答へ渡ることを確認しました")
}
