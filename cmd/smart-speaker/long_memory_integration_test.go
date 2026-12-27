package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationclock"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/participants"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// #604/#612/#640: 実際の会話の時計が古い会話をメモリ化する。抽出APIの
// 一時的な障害と再試行中の新しい発話を組み合わせ、原本・メモリ・次の応答を確かめる。
func TestLongMemoryLifecycleThroughConversationClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		dir := t.TempDir()
		history, err := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
		if err != nil {
			t.Fatal(err)
		}
		memories, err := memory.NewStore(filepath.Join(dir, "memories.json"))
		if err != nil {
			t.Fatal(err)
		}
		peers, err := participants.NewStore(filepath.Join(dir, "participants.json"))
		if err != nil {
			t.Fatal(err)
		}
		gw := gateway.New()
		services := runtimeServices{Gateway: gw, Deliver: gw.Deliver, History: history, Participants: peers}
		api, _, err := buildHTTPServer(app.Config{WebDistDir: dir}, memories, services)
		if err != nil {
			t.Fatal(err)
		}
		registry := buildToolRegistry(memories, services)
		executor := execution.NewDynamic(registry.AIHandlers)
		const oldMarker = "過去ログの原文識別子"
		const retainedFact = "観葉植物には日曜の朝に水をやる"
		oldText := oldMarker + strings.Repeat("長い相談の内容。", 100)
		var mu sync.Mutex
		var extracts, brainRequests []string
		payloads := func() ([]string, []string) {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(extracts), slices.Clone(brainRequests)
		}
		release := make(chan struct{})
		client := &http.Client{Transport: retentionTransport(func(r *http.Request) (*http.Response, error) {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			status := 200
			var body string
			switch r.URL.Path {
			case "/memory":
				mu.Lock()
				extracts = append(extracts, string(raw))
				n := len(extracts)
				mu.Unlock()
				if n == 1 {
					status = 503
					body = `{"error":{"message":"fixture unavailable"}}`
				} else {
					// 抽出中の新しい会話は先頭の退避対象に加えない。
					select {
					case <-release:
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
					result, _ := json.Marshal(map[string]any{"operations": []map[string]string{{"action": "add", "target_id": "", "content": retainedFact}}})
					response, _ := json.Marshal(map[string]string{"output_text": string(result)})
					body = string(response)
				}
			case "/brain":
				mu.Lock()
				brainRequests = append(brainRequests, string(raw))
				mu.Unlock()
				body = `{"id":"fixture","output":[{"type":"message","content":[{"type":"output_text","text":"{\"text\":\"確認したよ\"}"}]}]}`
			default:
				return nil, fmt.Errorf("想定外の通信: %s", r.URL)
			}
			return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
		})}
		creator, err := memory.NewOpenAIClient(memory.OpenAIClientConfig{APIKey: "fixture", Model: "fixture", Endpoint: "http://fixture/memory", HTTPClient: client, ImageURLs: history.ImageURLs})
		if err != nil {
			t.Fatal(err)
		}
		hook, err := memory.NewCreatorHook(memory.CreatorHookConfig{OperationCreator: creator, Memory: memories, Deliver: gw.Deliver, MaxHistoryBytes: 1500, RetainHistoryBytes: 1000})
		if err != nil {
			t.Fatal(err)
		}
		gen := generation.NewStore()
		flow, err := conversationflow.NewStage(conversationflow.Config{Generation: gen, Pause: playbackpause.NewStore()})
		if err != nil {
			t.Fatal(err)
		}
		brainNode, err := brain.NewStage(brain.Config{APIKey: "fixture", Endpoint: "http://fixture/brain", Model: "fixture", Client: client, Generation: gen, History: history, Memory: memories, Executor: executor, Tools: registry.Definitions})
		if err != nil {
			t.Fatal(err)
		}
		// 文字起こし/判断だけを代替し、その結果は製品のグラフと同じ入出力へ流す。
		source := &graph.Stage{Downstream: make(chan types.Event)}
		source.Run = func(ctx context.Context) { defer close(source.Downstream); <-ctx.Done() }
		// 応答依頼を受け取る。読み上げの品質は別のWebRTCシステムテストで扱う。
		sink := &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event)}
		sink.Run = func(ctx context.Context) {
			defer close(sink.Downstream)
			for {
				if _, ok := sink.Receive(ctx); !ok {
					return
				}
			}
		}
		clock := conversationclock.NewStage(conversationclock.Config{Actions: []conversationclock.QuietAction{memory.IdleAction{Hook: hook, History: history, Wait: 30 * time.Minute}}})
		g := graph.New()
		wireGraph(g, appStages{input: source, gateway: gw.Stage(), recorder: conversationrecorder.NewStage(conversationrecorder.Config{History: history}), flow: flow, brain: brainNode, clock: clock, response: sink})
		done := make(chan error, 1)
		go func() { done <- g.Run(ctx) }()
		defer func() { cancel(); <-done; _ = g.Close() }()
		voice := func(id, text string) {
			t.Helper()
			source.Downstream <- types.EventVoiceDecision{GenerationID: gen.Current(), Context: ctx, Reply: "了解", Record: types.ConversationInput{ID: id, Role: types.RoleUser, Source: types.RealtimeSource, CreatedAt: time.Now(), Record: types.ConversationRecord{Text: text}, ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, RealtimeContext: true}}}
			synctest.Wait()
		}
		active := func() string {
			t.Helper()
			response := httptest.NewRecorder()
			api.Handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/conversation?since=0001-01-01T00:00:00Z", nil))
			if response.Code != 200 {
				t.Fatal(response.Code, response.Body.String())
			}
			return response.Body.String()
		}
		voice("old", oldText)
		time.Sleep(31 * time.Minute)
		synctest.Wait()
		if got, _ := payloads(); len(got) != 0 {
			t.Fatal("現在の会話をメモリ化した")
		}
		voice("second", "別の質問")
		time.Sleep(29 * time.Minute)
		if err := gw.Deliver(ctx, types.ConversationInput{ID: "passive", Role: types.RoleSystem, Source: "fixture-sensor", Record: types.ConversationRecord{Text: "温度が変化した"}, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got, _ := payloads(); len(got) != 0 {
			t.Fatal("静かな時間の期限前にメモリ化した")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got, _ := payloads(); len(got) != 1 || !strings.Contains(got[0], oldMarker) || len(memories.Snapshot()) != 0 || !strings.Contains(active(), oldMarker) {
			t.Fatal("抽出失敗時に現在までの原本が残っていない", len(got))
		}
		// 次の会話から再び静かな時間を計り、同じ古い履歴だけを再試行する。
		time.Sleep(time.Minute)
		voice("third", "次の質問")
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		if got, _ := payloads(); len(got) != 2 || !strings.Contains(got[1], oldMarker) || strings.Contains(got[1], "次の質問") {
			t.Fatal("再試行の対象が変わった")
		}
		voice("during", "抽出中の新しい発話")
		close(release)
		synctest.Wait()
		if got := active(); strings.Contains(got, oldMarker) || !strings.Contains(got, "抽出中の新しい発話") || !strings.Contains(got, "次の質問") {
			t.Fatal("退避が新しい会話を失わせたか、古い会話が残った")
		}
		if got := memories.Snapshot(); len(got) != 1 || got[0].Content != retainedFact {
			t.Fatal("長期メモリが重複したか内容が違う", got)
		}
		originals, err := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		if err = originals.WalkOriginals(func(row types.ConversationInput) bool {
			if row.ID == "old" {
				found = row.TextRecord().Text == oldText
			}
			return true
		}); err != nil || !found {
			t.Fatal("再起動して原本を読むと取得不能", err)
		}
		response := httptest.NewRecorder()
		api.Handler.ServeHTTP(response, httptest.NewRequest("POST", "/api/conversation/user", strings.NewReader(`{"text":"植木のことを教えて"}`)))
		if response.Code != 202 {
			t.Fatal(response.Code, response.Body.String())
		}
		synctest.Wait()
		if _, got := payloads(); len(got) != 1 || !strings.Contains(got[0], retainedFact) || strings.Contains(got[0], oldMarker) || !strings.Contains(got[0], "抽出中の新しい発話") {
			t.Fatal("次の頭脳AIにメモリと現会話が届かないか、退避済み原本を再送した")
		}
		result := executor.Execute(ctx, types.ToolRequest{Name: "query_conversation_history", Arguments: json.RawMessage(`{"where":{"role":"user"}}`)})
		if !strings.Contains(string(result.Output), oldMarker) {
			t.Fatal("履歴を明示検索しても退避原本が見つからない")
		}
		t.Log("仮想2時間弱: 会話時計→メモリ化失敗→再試行中の新発話→退避→再起動時の原本と次の頭脳AIを確認")
	})
}
