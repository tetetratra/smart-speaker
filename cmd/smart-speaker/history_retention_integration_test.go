package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/participants"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/features/whiteboard"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// 通信先だけをプロセス内の偽APIへ置き換え、製品のHTTP入力・グラフ・ツール・保存を通す。
// synctestの仮想時計で待ち時間を進め、保存ファイルの時刻を書き換えずに確認する。
type retentionTransport func(*http.Request) (*http.Response, error)

func (f retentionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHTTPQuestionRetainsPreviousBoardForSixHours(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		dir := t.TempDir()
		history, err := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
		if err != nil {
			t.Fatal(err)
		}
		board, err := whiteboard.NewStore(filepath.Join(dir, "whiteboard.json"), whiteboard.WhiteboardTarget)
		if err != nil {
			t.Fatal(err)
		}
		peers, err := participants.NewStore(filepath.Join(dir, "participants.json"))
		if err != nil {
			t.Fatal(err)
		}
		gw := gateway.New()
		services := runtimeServices{AppContext: ctx, Gateway: gw, Deliver: gw.Deliver, History: history, Whiteboard: board, Participants: peers}
		reg := buildToolRegistry(nil, services)
		executor := execution.NewDynamic(reg.AIHandlers)
		server, _, err := buildHTTPServer(app.Config{WebDistDir: dir}, nil, services)
		if err != nil {
			t.Fatal(err)
		}
		const detail = "15時に青葉図書館で資料を受け取る"
		var payloads []string
		client := &http.Client{Transport: retentionTransport(func(r *http.Request) (*http.Response, error) {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			payloads = append(payloads, string(raw))
			var output []any
			if len(payloads) == 1 {
				args, _ := json.Marshal(map[string]any{"blocks": []any{map[string]any{"type": "markdown", "text": detail}}})
				output = []any{map[string]any{"type": "function_call", "call_id": "board", "name": "set_whiteboard", "arguments": string(args)}}
			} else {
				text := "表示したよ"
				if len(payloads) > 2 {
					text = "本文が見つからない"
					if strings.Contains(string(raw), detail) {
						text = detail
					}
				}
				reply, _ := json.Marshal(map[string]any{"text": text})
				output = []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(reply)}}}}
			}
			data, _ := json.Marshal(map[string]any{"id": "fixture", "output": output})
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(data)))}, nil
		})}
		gen := generation.NewStore()
		flow, err := conversationflow.NewStage(conversationflow.Config{Generation: gen, Pause: playbackpause.NewStore()})
		if err != nil {
			t.Fatal(err)
		}
		stage, err := brain.NewStage(brain.Config{APIKey: "fixture", Model: "fixture", Endpoint: "http://fixture/responses", Client: client, History: history, Generation: gen, Executor: executor, Tools: reg.Definitions, HistoryCheckpointPath: filepath.Join(dir, "prefix.json")})
		if err != nil {
			t.Fatal(err)
		}
		var replies []string
		sink := &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event)}
		sink.Run = func(ctx context.Context) {
			defer close(sink.Downstream)
			for {
				e, ok := sink.Receive(ctx)
				if !ok {
					return
				}
				if e, ok := e.(types.EventResponseRequest); ok {
					replies = append(replies, e.Text)
				}
			}
		}
		g := graph.New()
		wireGraph(g, appStages{gateway: gw.Stage(), recorder: conversationrecorder.NewStage(conversationrecorder.Config{History: history}), flow: flow, brain: stage, response: sink})
		done := make(chan error, 1)
		go func() { done <- g.Run(ctx) }()
		defer func() { cancel(); <-done; _ = g.Close() }()
		post := func(text string) {
			t.Helper()
			body, _ := json.Marshal(map[string]string{"text": text})
			w := httptest.NewRecorder()
			server.Handler.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation/user", strings.NewReader(string(body))))
			if w.Code != http.StatusAccepted {
				t.Fatal(w.Code, w.Body.String())
			}
			synctest.Wait()
		}
		start := time.Now()
		post("今日の予定をホワイトボードに表示して")
		if len(payloads) != 2 || len(replies) != 1 {
			t.Fatalf("初回: API=%d、応答=%v", len(payloads), replies)
		}
		var original types.ConversationInput
		for _, row := range history.Snapshot() {
			if row.Source == "set_whiteboard" {
				original = row
			}
		}
		if !original.RetainTitleOnly || !strings.Contains(original.TextRecord().Text, detail) || !original.CreatedAt.Equal(start) {
			t.Fatal("表示操作が保持対象として保存されていない", original)
		}
		time.Sleep(2 * time.Hour)
		post("さっき表示してくれた予定は何時にどこへ行くんだっけ？")
		if len(replies) != 2 || replies[1] != detail || len(payloads) != 3 {
			t.Fatal("過去の会話の詳細が頭脳AIへ届かない", replies, len(payloads))
		}
		rows, past, _ := history.ConversationSnapshot()
		if past != 3 || len(rows) != 5 {
			t.Fatal("30分の会話境界が維持されていない", rows, past)
		}
		time.Sleep(4*time.Hour - time.Nanosecond)
		model, _, _ := history.ModelConversationSnapshot()
		if model[1].TextRecord().Text != original.TextRecord().Text {
			t.Fatal("6時間より前に省略した")
		}
		time.Sleep(time.Nanosecond)
		post("朝の表示内容をもう一度教えて")
		if len(payloads) != 4 || strings.Contains(payloads[3], "set_whiteboard:") || !strings.Contains(payloads[3], "set_whiteboard") {
			t.Fatal("6時間経過後に本文だけを省略していない", payloads)
		}
		result := executor.Execute(ctx, types.ToolRequest{Name: "query_conversation_history", Arguments: json.RawMessage(`{"where":{"source":"set_whiteboard"}}`)})
		if !strings.Contains(string(result.Output), detail) {
			t.Fatal("履歴検索から本文が失われた", string(result.Output))
		}
		w := httptest.NewRecorder()
		server.Handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation?since=0001-01-01T00:00:00Z", nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), detail) {
			t.Fatal("画面用履歴から本文が失われた", w.Body.String())
		}
		if got := history.Snapshot()[1]; got.TextRecord().Text != original.TextRecord().Text {
			t.Fatal("原本が変わった", got)
		}
		t.Log("文字入力API→頭脳AI→表示ツール→保存→2時間後の質問→6時間経過時の省略→検索・画面用履歴の原本を確認。AI応答のみ偽API。")
	})
}
