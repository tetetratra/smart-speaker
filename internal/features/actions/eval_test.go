package actions_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestEvalJSUsesActionRuntimeWithoutRegistration(t *testing.T) {
	runtime, reg, records := setup(t)
	// 非公開アクションは自作アクションの内部から呼べる既存仕様を変えない。
	if _, err := runtime.Store.Save("", spec("fixture_note", `return {text: args.text};`, false)); err != nil {
		t.Fatal(err)
	}
	before := runtime.Store.List()
	if _, ok := reg.AIHandlers()["eval_js"]; !ok {
		t.Fatal("eval_jsがAIに公開されていません")
	}
	if _, ok := reg.AIHandlers()["fixture_note"]; ok {
		t.Fatal("非公開アクションが直接公開されています")
	}
	result := call(t, reg, "eval_js", map[string]any{"script": `
		const items = ["a", "b"].map(text => fixture_note({text}).text);
		return {items, total: [1, 2, 3].reduce((a,b)=>a+b,0),
			process: typeof process, require: typeof require, fetch: typeof fetch, promise: typeof Promise};
	`})
	if result["total"] != float64(6) || !reflect.DeepEqual(result["items"], []any{"a", "b"}) {
		t.Fatal(result)
	}
	for _, key := range []string{"process", "require", "fetch", "promise"} {
		if result[key] != "undefined" {
			t.Fatal(key, result[key])
		}
	}
	if !reflect.DeepEqual(runtime.Store.List(), before) {
		t.Fatal("一時実行で登録内容が変わりました")
	}
	if len(*records) != 2 {
		t.Fatal(*records)
	}
	for _, row := range *records {
		if row.Source != "fixture_note" || !row.UserAlreadyKnows || row.ModelShouldRespond {
			t.Fatal("子アクションの履歴が通常と異なります", row)
		}
	}
	if _, err := runtime.Store.Save("", spec("eval_js", `return {};`, true)); err == nil {
		t.Fatal("内蔵ツールと同名の登録を許可しました")
	}
}

func TestEvalJSErrorAndDeadline(t *testing.T) {
	runtime, reg, _ := setup(t)
	for _, args := range []map[string]any{
		{}, {"script": ""}, {"script": 1}, {"script": "return {};", "name": "extra"},
		{"script": "return 123;"}, {"script": "return {"}, {"script": "throw new Error('test');"},
	} {
		if got := call(t, reg, "eval_js", args); got["error"] == nil {
			t.Fatal(args, got)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	out := execution.NewDynamic(reg.AIHandlers).Execute(ctx, types.ToolRequest{Name: "eval_js", Arguments: json.RawMessage(`{"script":"while (true) {}"}`)})
	if !strings.Contains(string(out.Output), "実行期限") {
		t.Fatal(string(out.Output))
	}
	if len(runtime.Store.List()) != 0 {
		t.Fatal("失敗した一時実行が保存されました")
	}
}

func TestEvalJSSameManualExecutionHistory(t *testing.T) {
	runtime, _, records := setup(t)
	if _, err := runtime.Store.Save("", spec("fixture_note", `return {text: args.text};`, true)); err != nil {
		t.Fatal(err)
	}
	result, err := runtime.ExecuteManual(context.Background(), "builtin:eval_js", map[string]any{"script": `return fixture_note({text:"確認"});`})
	if err != nil || result["text"] != "確認" {
		t.Fatal(result, err)
	}
	var calls []types.ConversationInput
	for _, row := range *records {
		if row.Role == types.RoleTool {
			calls = append(calls, row)
		}
	}
	if len(calls) != 2 || calls[0].Source != "fixture_note" || !calls[0].UserAlreadyKnows || calls[1].Source != "eval_js" || calls[1].UserAlreadyKnows {
		t.Fatal(calls)
	}
}

func TestEvalJSDefinitionStableAndDiscoverable(t *testing.T) {
	runtime, reg, _ := setup(t)
	find := func() map[string]any {
		for _, def := range reg.Definitions() {
			if d := def.(map[string]any); d["name"] == "eval_js" {
				return d
			}
		}
		t.Fatal("定義がありません")
		return nil
	}
	before := find()
	if _, err := runtime.Store.Save("", actions.Spec{Name: "fixture", Description: "確認用", Parameters: json.RawMessage(`{"type":"object"}`), Script: `return {};`}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, find()) || before["strict"] != true {
		t.Fatal(before, find())
	}
	if got := call(t, reg, "show_action", map[string]any{"name": "eval_js"}); got["action"] == nil {
		t.Fatal(got)
	}
}
