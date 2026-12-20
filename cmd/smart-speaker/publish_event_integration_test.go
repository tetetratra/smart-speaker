package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/schedule"
	"github.com/tetetratra/smart-speaker/internal/features/events"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// 会話と共通のツール登録・グラフ接続を使い、スケジュールからの発行が
// history_onlyに抑制されず、履歴保存・購読・頭脳AIへの依頼まで届くことを確認する。
func TestPublishEventFromScheduleLocal(t *testing.T) {
	for _, respond := range []bool{false, true} {
		t.Run(fmt.Sprintf("model_should_respond=%t", respond), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			requests := make(chan json.RawMessage, 4)
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				requests <- payload
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\": null, \"text\": \"予定を確認しました。\"}"}]}]}`))
			}))
			defer api.Close()
			history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
			if err != nil {
				t.Fatal(err)
			}
			gw := gateway.New()
			var runner *script.Runner
			service, err := schedules.New(filepath.Join(t.TempDir(), "schedules.json"), func(ctx context.Context, d schedules.Delivery) error {
				if d.Test {
					return runner.TestWithEvent(ctx, d.ID, d.Name, d.Script, d.Event)
				}
				return runner.RunWithEvent(ctx, d.ID, d.Name, d.Script, d.Event)
			})
			if err != nil {
				t.Fatal(err)
			}
			sources := plugin.Sources(nil)
			sources[events.Source] = events.SourceDescription
			service.SetSources(sources)
			scheduleStage := schedule.New(service)
			registry := buildToolRegistry(nil, runtimeServices{AppContext: ctx, Deliver: gw.Deliver, Schedules: service})
			executor := execution.NewDynamic(registry.Handlers)
			runner = script.New(executor.Execute, scheduleStage.Deliver).WithNames(registry.Names).WithTitle(executor.Title)
			gen := generation.NewStore()
			flow, err := conversationflow.NewStage(conversationflow.Config{Generation: gen, Pause: playbackpause.NewStore()})
			if err != nil {
				t.Fatal(err)
			}
			inputs := make(chan types.ConversationInput, 32)
			flow.ReceiveFilters = append(flow.ReceiveFilters, func(_ context.Context, event types.Event) bool {
				if input, ok := event.(types.EventConversationInput); ok {
					inputs <- input.ConversationInput
				}
				return true
			})
			brainStage, err := brain.NewStage(brain.Config{APIKey: "local", Endpoint: api.URL, Model: "local", Client: api.Client(),
				Tools: registry.Definitions, Executor: executor, History: history, Generation: gen})
			if err != nil {
				t.Fatal(err)
			}
			g := graph.New()
			wireGraph(g, appStages{gateway: gw.Stage(), recorder: conversationrecorder.NewStage(conversationrecorder.Config{History: history}),
				flow: flow, brain: brainStage, schedule: scheduleStage.Stage()})
			done := make(chan error, 1)
			go func() { done <- g.Run(ctx) }()
			defer func() { cancel(); <-done; _ = g.Close() }()

			call := func(name string, args map[string]any) map[string]any {
				t.Helper()
				raw, err := json.Marshal(args)
				if err != nil {
					t.Fatal(err)
				}
				result := executor.Execute(ctx, types.ToolRequest{Name: name, Arguments: raw})
				var output map[string]any
				if err := json.Unmarshal(result.Output, &output); err != nil || output["error"] != nil {
					t.Fatalf("%sの実行に失敗: %s (%v)", name, result.Output, err)
				}
				return output
			}
			call("register_schedule", map[string]any{"name": "イベントの購読", "trigger": map[string]any{"type": "event", "source": events.Source},
				"script": `if (event.metadata.kind === "meeting_before_start") { set_whiteboard({content: event.title + ": " + event.text}); }`})
			publisher := call("register_schedule", map[string]any{"name": "イベントの発行", "trigger": map[string]any{"type": "after", "seconds": 3600},
				"script": fmt.Sprintf(`publish_event({title: "定例会議", text: "定例会議の開始5分前です。", metadata: JSON.stringify({kind: "meeting_before_start"}), model_should_respond: %t});`, respond)})
			publisherID := publisher["schedule"].(map[string]any)["id"].(string)
			call("test_schedule", map[string]any{"id": publisherID, "event": ""})

			var eventSeen, toolSeen, subscriberSeen, answerSaved bool
			var eventID string
			for !eventSeen || !toolSeen || !subscriberSeen {
				select {
				case input := <-inputs:
					switch input.Record.Source {
					case types.BrainSource:
						answerSaved = true
					case events.Source:
						if !input.Subscribable || input.RealtimeContext || input.ModelShouldRespond != respond || input.Record.Title != "定例会議" ||
							input.Record.Text != "定例会議の開始5分前です。" || input.Record.Metadata["kind"] != "meeting_before_start" ||
							input.Record.ID == "" || input.Record.CreatedAt.IsZero() {
							t.Fatalf("発行した入力が不正: %#v", input)
						}
						eventSeen = true
						eventID = input.Record.ID
					case "publish_event":
						if input.Subscribable || input.ModelShouldRespond || input.Record.Role != types.RoleTool {
							t.Fatalf("ツールの実行結果が購読または応答対象になりました: %#v", input)
						}
						toolSeen = true
					case "set_whiteboard":
						if !strings.Contains(input.Record.Arguments, "定例会議の開始5分前です。") || input.Subscribable {
							t.Fatalf("購読スケジュールの実行結果が不正: %#v", input)
						}
						subscriberSeen = true
					}
				case <-ctx.Done():
					t.Fatalf("発行から購読まで届きません: event=%t tool=%t subscriber=%t", eventSeen, toolSeen, subscriberSeen)
				}
			}
			if respond {
				select {
				case request := <-requests:
					if !strings.Contains(string(request), "定例会議の開始5分前です。") {
						t.Fatalf("頭脳AIにイベント本文が渡りません: %s", request)
					}
				case <-ctx.Done():
					t.Fatal("history_onlyのスケジュールから頭脳AIへ依頼が届きません")
				}
				// APIの受付だけで終了すると、返答の保存中に一時ディレクトリが削除される。
				// 記録係が返答を保存し、会話の流れへ渡すところまで待つ。
				for !answerSaved {
					select {
					case input := <-inputs:
						answerSaved = input.Record.Source == types.BrainSource
					case <-ctx.Done():
						t.Fatal("頭脳AIの返答が履歴に保存されません")
					}
				}
			}
			timer := time.NewTimer(100 * time.Millisecond)
			defer timer.Stop()
		drain:
			for {
				select {
				case request := <-requests:
					t.Fatalf("不要な頭脳AIへの依頼です: %s", request)
				case input := <-inputs:
					if input.Record.Source == "set_whiteboard" || input.Record.ID == eventID {
						t.Fatalf("イベントの購読が一度を超えました: %#v", input)
					}
				case <-timer.C:
					break drain
				}
			}
			var count int
			for _, record := range history.Snapshot() {
				if record.ID != eventID {
					continue
				}
				count++
				if record.Subscribable == nil || !*record.Subscribable ||
					record.ModelShouldRespond == nil || *record.ModelShouldRespond != respond ||
					record.RealtimeContext == nil || *record.RealtimeContext {
					t.Fatalf("イベントの購読・応答のフラグが履歴に保たれていません: %#v", record)
				}
			}
			if count != 1 {
				t.Fatalf("発行したイベントを1件だけ保存する: %d", count)
			}
		})
	}
}
