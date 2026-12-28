package actions_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/tools/registry"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func spec(name, code string, public bool) actions.Spec {
	return actions.Spec{Name: name, Description: "確認用の処理", Parameters: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}`), Script: code, AICallable: public}
}
func setup(t *testing.T) (*actions.Runtime, *registry.Registry, *[]types.ConversationInput) {
	t.Helper()
	s, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var records []types.ConversationInput
	deliver := func(_ context.Context, input types.ConversationInput) error {
		records = append(records, input)
		return nil
	}
	runtime := &actions.Runtime{Store: s, Deliver: deliver}
	reg := registry.New(registry.Config{Actions: runtime, Deliver: deliver})
	runtime.Names, runtime.Builtins = reg.Names, reg.Builtins
	s.Builtins = reg.BuiltinNames
	executor := execution.NewDynamic(reg.Handlers)
	runtime.Execute, runtime.Title = executor.Execute, executor.Title
	return runtime, reg, &records
}
func call(t *testing.T, reg *registry.Registry, name string, args map[string]any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(args)
	out := execution.NewDynamic(reg.AIHandlers).Execute(context.Background(), types.ToolRequest{Name: name, Arguments: raw})
	var result map[string]any
	if err := json.Unmarshal(out.Output, &result); err != nil {
		t.Fatal(err)
	}
	return result
}
func TestNestedPrivateActionUsesNormalToolHistory(t *testing.T) {
	runtime, reg, records := setup(t)
	if _, err := runtime.Store.Save("", spec("private_note", `return set_whiteboard({content: args.text});`, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Store.Save("", spec("public_note", `return private_note(args);`, true)); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.AIHandlers()["private_note"]; ok {
		t.Fatal("非公開アクションをAIが直接呼べます")
	}
	for _, raw := range reg.Definitions() {
		if raw.(map[string]any)["name"] == "private_note" {
			t.Fatal("非公開の定義がAIに渡っています")
		}
	}
	result := call(t, reg, "public_note", map[string]any{"text": "メモ"})
	if result == nil || len(result) != 0 {
		t.Fatal(result)
	}
	if len(*records) != 2 || (*records)[0].Source != "set_whiteboard" || (*records)[1].Source != "private_note" {
		t.Fatal(*records)
	}
	for _, record := range *records {
		if !record.UserAlreadyKnows || record.ModelShouldRespond || record.Subscribable || strings.Contains(record.TextRecord().Text, "instructions") {
			t.Fatal(record)
		}
	}
	if result := call(t, reg, "public_note", map[string]any{"text": 3}); result["error"] == nil {
		t.Fatal(result)
	}
}
func TestManagementToolsPersistAndUpdateVisibility(t *testing.T) {
	runtime, reg, _ := setup(t)
	input := map[string]any{"name": "new_action", "description": "確認", "parameters": `{"type":"object"}`, "script": "return {value: 1};", "ai_callable": false}
	result := call(t, reg, "register_action", input)
	if result["error"] != nil {
		t.Fatal(result)
	}
	a := runtime.Store.List()[0]

	input["id"], input["ai_callable"], input["script"] = a.ID, true, "return {value: 2};"
	if result := call(t, reg, "update_action", input); result["error"] != nil {
		t.Fatal(result)
	}
	if result := call(t, reg, "new_action", map[string]any{}); result["value"] != float64(2) {
		t.Fatal(result)
	}
	if result := call(t, reg, "list_actions", map[string]any{}); result["actions"] == nil {
		t.Fatal(result)
	}
	if result := call(t, reg, "delete_action", map[string]any{"id": a.ID}); result["error"] != nil {
		t.Fatal(result)
	}
	if _, ok := reg.Handlers()["new_action"]; ok {
		t.Fatal("削除後も呼べます")
	}
}
func TestStoreRejectsNamesSchemasAndRollsBack(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "actions.json")
	store, err := actions.New(path)
	if err != nil {
		t.Fatal(err)
	}
	original := spec("saved", `return args;`, true)
	a, err := store.Save("", original)
	if err != nil {
		t.Fatal(err)
	}
	store2, err := actions.New(path)
	if err != nil || len(store2.List()) != 1 {
		t.Fatal(store2, err)
	}
	for _, name := range []string{"saved", "bad-name", "1start", "return", "args", "event", "JSON", "Promise"} {
		if _, err := store.Save("", spec(name, `return args;`, true)); err == nil {
			t.Fatal(name)
		}
	}
	invalid := spec("invalid", `return args;`, true)
	invalid.Parameters = json.RawMessage(`{"type":"array"}`)
	if _, err := store.Save("", invalid); err == nil {
		t.Fatal("配列の引数定義を保存しました")
	}
	original.Script = `return (`
	if _, err := store.Save(a.ID, original); err == nil {
		t.Fatal("構文エラーを保存しました")
	}
	if store.List()[0].Script != `return args;` {
		t.Fatal(store.List())
	}
}
func TestScheduleCollectsNestedFailuresEvenWhenHandled(t *testing.T) {
	runtime, reg, _ := setup(t)
	action, err := runtime.Store.Save("", actions.Spec{Name: "handles_error", Description: "確認", Parameters: json.RawMessage(`{"type":"object","properties":{"event":{"type":"object"}},"required":["event"],"additionalProperties":false}`), Script: `set_whiteboard({content: ""}); return {handled: true};`})
	if err != nil {
		t.Fatal(err)
	}
	executor := execution.NewDynamic(reg.Handlers)
	runner := script.New(executor.Execute, runtime.Deliver).WithActions(func(id string) (actions.Action, error) { return actions.ScheduledAction(runtime.List(), id) })
	if err := runner.Run(context.Background(), "s", action.ID, json.RawMessage(`{"source":"schedule"}`), false); err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(context.Background(), "s", action.ID, json.RawMessage(`{"source":"schedule"}`), true); err == nil || !strings.Contains(err.Error(), "content is required") {
		t.Fatal(err)
	}
}

func TestScheduleRecordsActionsInResultOrder(t *testing.T) {
	for _, code := range []string{
		`nested_note({text: args.event.text}); return nested_note({text: ""});`,
		`[{text:args.event.text}, {text: ""}].map(value => nested_note(value)); return {};`,
	} {
		t.Run(code, func(t *testing.T) {
			runtime, reg, records := setup(t)
			for _, action := range []actions.Spec{
				spec("nested_note", `return set_whiteboard({content: args.text});`, false),
				{Name: "parent_note", Description: "確認", Parameters: json.RawMessage(`{"type":"object","properties":{"event":{"type":"object"}},"required":["event"],"additionalProperties":false}`), Script: code},
			} {
				if _, err := runtime.Store.Save("", action); err != nil {
					t.Fatal(err)
				}
			}
			executor := execution.NewDynamic(reg.Handlers)
			runner := script.New(executor.Execute, runtime.Deliver).WithActions(func(id string) (actions.Action, error) { return actions.ScheduledAction(runtime.List(), id) })
			var parentID string
			for _, a := range runtime.List() {
				if a.Name == "parent_note" {
					parentID = a.ID
				}
			}
			if err := runner.Run(context.Background(), "s", parentID, json.RawMessage(`{"text":"確認"}`), true); err == nil {
				t.Fatal("空の書き込みが失敗していません")
			}
			var calls []types.ConversationInput
			for _, input := range *records {
				if input.Role == types.RoleTool {
					calls = append(calls, input)
				}
			}
			var names []string
			for _, call := range calls {
				names = append(names, call.Source)
				if !call.UserAlreadyKnows {
					t.Fatal("スケジュール内部の実行記録が表示される", call)
				}
			}
			want := []string{"set_whiteboard", "nested_note", "set_whiteboard", "nested_note", "parent_note"}
			if !reflect.DeepEqual(names, want) || calls[2].Error == "" {
				t.Fatal(calls)
			}
		})
	}
}
func TestRecursionAndDeadlineStopNestedExecution(t *testing.T) {
	runtime, reg, _ := setup(t)
	_, err := runtime.Store.Save("", spec("recursive", `return recursive(args);`, true))
	if err != nil {
		t.Fatal(err)
	}
	result := call(t, reg, "recursive", map[string]any{"text": "確認"})
	if result["error"] == nil {
		t.Fatal(result)
	}
	_, err = runtime.Store.Save("", spec("loop_forever", `while (true) {}`, true))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	raw := json.RawMessage(`{"text":"確認"}`)
	resultRecord := execution.NewDynamic(reg.Handlers).Execute(ctx, types.ToolRequest{Name: "loop_forever", Arguments: raw})
	if !strings.Contains(string(resultRecord.Output), "実行期限") {
		t.Fatal(string(resultRecord.Output))
	}
}
func TestHTTPCRUDAndBuiltinProtection(t *testing.T) {
	runtime, _, _ := setup(t)
	mux := http.NewServeMux()
	actions.RegisterHTTP(mux, runtime)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest(method, path, strings.NewReader(body)))
		return r
	}
	input, _ := json.Marshal(spec("http_action", `return args;`, false))
	created := request("POST", "/api/actions", string(input))
	if created.Code != 201 {
		t.Fatal(created.Code, created.Body.String())
	}
	a := runtime.Store.List()[0]
	listed := request("GET", "/api/actions", "")
	if listed.Code != 200 || !strings.Contains(listed.Body.String(), "set_whiteboard") {
		t.Fatal(listed.Body.String())
	}
	if out := request("PUT", "/api/actions/"+a.ID, string(input)); out.Code != 200 {
		t.Fatal(out.Body.String())
	}
	if out := request("DELETE", "/api/actions/builtin:set_whiteboard", ""); out.Code != 404 {
		t.Fatal(out.Code)
	}
	if out := request("DELETE", "/api/actions/"+a.ID, ""); out.Code != 204 {
		t.Fatal(out.Code)
	}
	if out := request("POST", "/api/actions", string(input)+` {}`); out.Code != 400 {
		t.Fatal(out.Code)
	}
}

func TestNestedDeliveryFailureIsNotOverwrittenByParentRecord(t *testing.T) {
	runtime, reg, _ := setup(t)
	calls := 0
	runtime.Deliver = func(context.Context, types.ConversationInput) error {
		calls++
		if calls == 1 {
			return fmt.Errorf("子の記録を送信できません")
		}
		return nil
	}
	if _, err := runtime.Store.Save("", spec("child_handles", `set_whiteboard({content:args.text}); return {handled:true};`, false)); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Store.Save("", spec("parent_calls", `return child_handles(args);`, true)); err != nil {
		t.Fatal(err)
	}
	out := call(t, reg, "parent_calls", map[string]any{"text": "確認"})
	if out["error"] == nil || !strings.Contains(out["error"].(string), "子の記録") {
		t.Fatal(out)
	}
}

func TestShortDescriptionPersistsAndProvidesCommonTitle(t *testing.T) {
	runtime, reg, _ := setup(t)
	input := map[string]any{"name": "test_title", "description": "頭脳AI向けの詳しい説明", "short_description": "短い見出し", "parameters": `{"type":"object","properties":{},"additionalProperties":false}`, "script": "return {};", "ai_callable": true}
	out := call(t, reg, "register_action", input)
	if out["error"] != nil {
		t.Fatal(out)
	}
	a := runtime.Store.List()[0]
	if a.ShortDescription != "短い見出し" || a.Description != "頭脳AI向けの詳しい説明" {
		t.Fatal(a)
	}
	executor := execution.NewDynamic(reg.Handlers)
	if got := executor.Title(a.Name, json.RawMessage(`{}`)); got != "test_title: 短い見出し" {
		t.Fatal(got)
	}
	shown := call(t, reg, "show_action", map[string]any{"name": "test_title"})
	if shown["action"].(map[string]any)["short_description"] != "短い見出し" {
		t.Fatal(shown)
	}
}
