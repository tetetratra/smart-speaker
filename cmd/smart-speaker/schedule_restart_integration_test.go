package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/schedule"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/events"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/features/whiteboard"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// #365/#385/#503/#643: 手動テスト・日時/繰返し・イベント購読を同時に
// 登録し、長い停止からの起動と次の起動を通して実行と通知の重複を防ぐ。
func TestScheduleRecoveryThroughHTTPAndActionGraph(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		var unexpectedBrainCalls atomic.Int32
		run := func(phase int) {
			t.Helper()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			history, err := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
			if err != nil {
				t.Fatal(err)
			}
			board, err := whiteboard.NewStore(filepath.Join(dir, "board.json"), whiteboard.WhiteboardTarget)
			if err != nil {
				t.Fatal(err)
			}
			actionStore, err := actions.New(filepath.Join(dir, "actions.json"))
			if err != nil {
				t.Fatal(err)
			}
			gw := gateway.New()
			var runner *script.Runner
			svc, err := schedules.New(filepath.Join(dir, "schedules.json"), func(ctx context.Context, d schedules.Delivery) error {
				return runner.Run(ctx, d.ID, d.ActionID, d.Event, d.Test)
			})
			if err != nil {
				t.Fatal(err)
			}
			svc.SetSources(map[string]string{events.ExternalSource: events.ExternalSourceDescription})
			scheduleStage := schedule.New(svc)
			services := runtimeServices{AppContext: ctx, Gateway: gw, Deliver: gw.Deliver, History: history, Whiteboard: board, Actions: &actions.Runtime{Store: actionStore, Deliver: gw.Deliver}, Schedules: svc}
			registry := buildToolRegistry(nil, services)
			executor := execution.NewDynamic(registry.Handlers)
			runner = script.New(executor.Execute, scheduleStage.Deliver).WithActions(svc.ResolveAction).WithTitle(executor.Title)
			api, _, err := buildHTTPServer(app.Config{WebDistDir: dir}, nil, services)
			if err != nil {
				t.Fatal(err)
			}
			flow, err := conversationflow.NewStage(conversationflow.Config{Generation: generation.NewStore(), Pause: playbackpause.NewStore()})
			if err != nil {
				t.Fatal(err)
			}
			recorder := conversationrecorder.NewStage(conversationrecorder.Config{History: history})
			recorderDone := make(chan struct{})
			runRecorder := recorder.Run
			recorder.Run = func(ctx context.Context) { defer close(recorderDone); runRecorder(ctx) }
			noBrain := &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event)}
			noBrain.Run = func(ctx context.Context) {
				defer close(noBrain.Downstream)
				for {
					if _, ok := noBrain.Receive(ctx); !ok {
						return
					}
					unexpectedBrainCalls.Add(1)
				}
			}
			g := graph.New()
			wireGraph(g, appStages{gateway: gw.Stage(), recorder: recorder, flow: flow, schedule: scheduleStage.Stage(), brain: noBrain})
			done := make(chan error, 1)
			go func() { done <- g.Run(ctx) }()
			defer func() { cancel(); <-done; <-recorderDone; _ = g.Close(); synctest.Wait() }()
			synctest.Wait()
			request := func(method, path, body string, want int) string {
				t.Helper()
				response := httptest.NewRecorder()
				api.Handler.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
				if response.Code != want {
					t.Fatalf("%s %s status=%d body=%s", method, path, response.Code, response.Body.String())
				}
				synctest.Wait()
				return response.Body.String()
			}
			register := func(name, trigger string) string {
				t.Helper()
				action := scheduledFixture(t, services.Actions, name, name, fmt.Sprintf("set_whiteboard({content:%q});", name+"-result"))
				body := request("POST", "/api/schedules", fmt.Sprintf(`{"action_id":%q,"trigger":%s}`, action.ID, trigger), 201)
				var result struct{ Schedule schedules.Schedule }
				if err := json.Unmarshal([]byte(body), &result); err != nil || result.Schedule.ID == "" {
					t.Fatal(body, err)
				}
				return result.Schedule.ID
			}
			counts := func(once, repeat, sub int) {
				t.Helper()
				want := map[string]int{"once-result": once, "repeat-result": repeat, "sub-result": sub}
				got := map[string]int{}
				starts := map[string]int{}
				for _, row := range history.Snapshot() {
					if row.Source == "schedule" {
						for _, name := range []string{"once", "repeat", "sub"} {
							if row.Title == "スケジュール開始："+name {
								starts[name+"-result"]++
							}
						}
					}
					if row.Source == "set_whiteboard" {
						for marker := range want {
							if strings.Contains(row.TextRecord().Text, marker) {
								got[marker]++
							}
						}
						if row.Subscribable || row.ModelShouldRespond {
							t.Fatal("表示操作の結果で再発火またはAI呼び出しを要求した")
						}
					}
				}
				for marker, n := range want {
					if got[marker] != n || starts[marker] != n {
						t.Fatalf("phase=%d %s 実行=%d 開始=%d want=%d", phase, marker, got[marker], starts[marker], n)
					}
				}
				if unexpectedBrainCalls.Load() != 0 {
					t.Fatal("返答不要のスケジュールが頭脳AIを呼び出した")
				}
			}
			emit := func(name string) { request("POST", "/api/events", fmt.Sprintf(`{"name":%q,"payload":{}}`, name), 202) }
			switch phase {
			case 0:
				id := register("once", `{"after_seconds":120}`)
				register("repeat", `{"cron":"*/5 * * * *","timezone":"Asia/Tokyo"}`)
				register("sub", `{"source":"external_event","title":"fixture_match"}`)
				request("POST", "/api/schedules/"+id+"/test", `{}`, 200)
				emit("fixture_other")
				emit("fixture_match")
				counts(1, 0, 1)
				time.Sleep(time.Second)
				synctest.Wait()
				counts(1, 0, 1)
			case 1:
				// 停止中の繰返し発火をまとめ、期限切れの一度きりの実行を一度だけ行う。
				counts(2, 1, 1)
				emit("fixture_other")
				emit("fixture_match")
				counts(2, 1, 2)
				time.Sleep(6 * time.Minute)
				synctest.Wait()
				counts(2, 2, 2)
				if listed := request("GET", "/api/schedules", "", 200); strings.Contains(listed, `"after_seconds":120`) {
					t.Fatal("実行済み一度きりのスケジュールが残った")
				}
			case 2:
				counts(2, 2, 2)
				time.Sleep(time.Second)
				synctest.Wait()
				counts(2, 2, 2)
			}
		}
		run(0)
		time.Sleep(12 * time.Hour) // 本体停止中。仮想時計なので実時間の待機なし。
		run(1)
		run(2)
	})
}
