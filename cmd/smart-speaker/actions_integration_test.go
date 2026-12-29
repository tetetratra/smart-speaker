package main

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

	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/schedule"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// 頭脳AIの応答だけをローカルHTTPへ置き換え、作成後の定義更新と子の画面操作まで実際の配線を通す。
func TestBrainManagesAndCallsCustomAction(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var mu sync.Mutex
	step := 0
	actionID := ""
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var request struct {
			Input []map[string]any `json:"input"`
			Tools []map[string]any `json:"tools"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid", 400)
			return
		}
		if step == 1 {
			found := false
			for _, def := range request.Tools {
				if def["name"] == "ai_note" {
					found = true
				}
			}
			if !found {
				t.Error("作成直後のアクション定義が頭脳AIに渡っていません")
			}
			for _, item := range request.Input {
				if item["type"] == "function_call_output" {
					var out struct {
						Action actions.Action `json:"action"`
					}
					_ = json.Unmarshal([]byte(item["output"].(string)), &out)
					actionID = out.Action.ID
				}
			}
			if actionID == "" {
				t.Error("作成したIDが頭脳AIへ返っていません")
			}
		}
		name := ""
		args := map[string]any{}
		switch step {
		case 0, 2:
			name = "register_action"
			if step == 2 {
				name = "update_action"
				args["id"] = actionID
			}
			args["name"], args["description"], args["parameters"], args["ai_callable"] = "ai_note", "確認用の表示", `{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`, true
			args["script"] = `return set_whiteboard({content:args.text});`
			if step == 2 {
				args["script"] = `set_whiteboard({content:args.text}); return set_whiteboard({content:"2つ目の表示"});`
			}
		case 1, 3:
			name = "ai_note"
			args["text"] = "AIから作成して実行"
			if step == 3 {
				args["text"] = "AIから更新して実行"
			}
		case 4:
			name = "delete_action"
			args["id"] = actionID
		case 5:
			name = "eval_js"
			args["script"] = `set_whiteboard({content:"一時実行の表示"}); return {total: [1, 2, 3].reduce((a,b)=>a+b,0)};`
		case 6:
			found := false
			for _, item := range request.Input {
				if item["type"] == "function_call_output" {
					var out map[string]any
					_ = json.Unmarshal([]byte(item["output"].(string)), &out)
					found = out["total"] == float64(6)
				}
			}
			if !found {
				t.Error("一時実行の結果が頭脳AIへ返っていません")
			}
		}
		var output []any
		if name != "" {
			raw, _ := json.Marshal(args)
			output = []any{map[string]any{"type": "function_call", "call_id": "call_" + name + time.Now().Format("150405.000000000"), "name": name, "arguments": string(raw)}}
		} else {
			output = []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": `{"recipient":null,"text":"アクションの確認が終わりました"}`}}}}
		}
		step++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"output": output})
	}))
	defer api.Close()
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	store, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	gw := gateway.New()
	runtime := &actions.Runtime{Store: store, Deliver: gw.Deliver}
	registry := buildToolRegistry(nil, runtimeServices{AppContext: ctx, Gateway: gw, Deliver: gw.Deliver, Actions: runtime})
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
	brainStage, err := brain.NewStage(brain.Config{APIKey: "local", Endpoint: api.URL, Model: "local", Client: api.Client(), Tools: registry.Definitions, Executor: execution.NewDynamic(registry.AIHandlers), History: history, Generation: gen})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New()
	wireGraph(g, appStages{gateway: gw.Stage(), recorder: conversationrecorder.NewStage(conversationrecorder.Config{History: history}), flow: flow, brain: brainStage})
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { cancel(); <-done; _ = g.Close() }()
	if err := gw.Deliver(ctx, types.ConversationInput{Role: types.RoleSystem, Source: "test", Record: types.ConversationRecord{Text: "アクションを作成、実行、更新、削除し、一時的なJSを実行してください"}, ConversationFlags: types.ConversationFlags{ModelShouldRespond: true}}); err != nil {
		t.Fatal(err)
	}
	var before, after, second, evaluated, evalRecord, finished bool
	for !finished {
		select {
		case input := <-inputs:
			record := input
			if record.Error != "" {
				t.Fatal(record.Source, record.Error)
			}
			if record.Role == types.RoleTool && record.UserAlreadyKnows != (record.Source == "set_whiteboard") {
				t.Fatal("直接呼び出しと内部呼び出しの表示指定が違う", record)
			}
			if record.Source == "set_whiteboard" {
				if input.ModelShouldRespond {
					t.Fatal("子の結果で再応答しました")
				}
				if record.TextRecord().Text != "" {
					before = before || strings.Contains(record.TextRecord().Text, "作成")
					after = after || strings.Contains(record.TextRecord().Text, "更新")
					second = second || strings.Contains(record.TextRecord().Text, "2つ目の表示")
					evaluated = evaluated || strings.Contains(record.TextRecord().Text, "一時実行の表示")
				}
			}
			if record.Source == "eval_js" {
				evalRecord = true
			}
			if record.Source == types.BrainSource {
				finished = true
			}
		case <-ctx.Done():
			t.Fatal("頭脳AIの処理が完了しません")
		}
	}
	if !before || !after || !second || !evaluated || !evalRecord || len(store.List()) != 0 {
		t.Fatal(before, after, second, evaluated, evalRecord, store.List())
	}
}

func TestScheduleReminderFollowsPriorToolHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	requests := make(chan json.RawMessage, 2)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&raw)
		requests <- raw
		_, _ = w.Write([]byte(`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\": null, \"text\": \"確認しました\"}"}]}]}`))
	}))
	defer api.Close()
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	service, err := schedules.New(filepath.Join(t.TempDir(), "schedules.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	scheduleStage := schedule.New(service)
	// 実行結果のキューだけを止める。別のgatewayへ送ると、リマインドだけが先にAIへ到達する。
	release := make(chan struct{})
	run := scheduleStage.Stage().Run
	scheduleStage.Stage().Run = func(ctx context.Context) {
		select {
		case <-release:
			run(ctx)
		case <-ctx.Done():
			close(scheduleStage.Stage().Downstream)
		}
	}
	gw := gateway.New()
	actionRuntime := fixtureActionRuntime(t, gw.Deliver)
	registry := buildToolRegistry(nil, runtimeServices{Deliver: gw.Deliver, Actions: actionRuntime, Schedules: service})
	executor := execution.NewDynamic(registry.Handlers)
	runner := script.New(executor.Execute, scheduleStage.Deliver).WithActions(service.ResolveAction)
	gen := generation.NewStore()
	flow, err := conversationflow.NewStage(conversationflow.Config{Generation: gen, Pause: playbackpause.NewStore()})
	if err != nil {
		t.Fatal(err)
	}
	brainStage, err := brain.NewStage(brain.Config{APIKey: "local", Endpoint: api.URL, Model: "local", VoiceModels: map[types.BrainTier]brain.ModelSettings{types.BrainTierMedium: {Model: "local-medium", ReasoningEffort: "medium"}}, Client: api.Client(), Tools: registry.Definitions, Executor: executor, History: history, Generation: gen})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New()
	wireGraph(g, appStages{gateway: gw.Stage(), recorder: conversationrecorder.NewStage(conversationrecorder.Config{History: history}), flow: flow, brain: brainStage, schedule: scheduleStage.Stage()})
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { cancel(); <-done; _ = g.Close() }()
	action := scheduledFixture(t, actionRuntime, "order_fixture", "順序確認", `set_whiteboard({content:"順序確認の固有本文"}); remind({text:"今ホワイトボードに書いた内容を読み上げて", tier:"medium"});`)
	if err := runner.Run(ctx, "order", action.ID, json.RawMessage(`{"source":"schedule"}`), false); err != nil {
		t.Fatal(err)
	}
	select {
	case request := <-requests:
		t.Fatalf("先行処理より前に頭脳AIへ届きました: %s", request)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case request := <-requests:
		if !strings.Contains(string(request), `"model":"local-medium"`) || !strings.Contains(string(request), `"effort":"medium"`) {
			t.Fatalf("難易度が頭脳AIへ届きません: %s", request)
		}
		if !strings.Contains(string(request), "順序確認の固有本文") {
			t.Fatalf("先行処理の結果がAI履歴にありません: %s", request)
		}
	case <-ctx.Done():
		t.Fatal("リマインドが頭脳AIへ届きません")
	}
}
