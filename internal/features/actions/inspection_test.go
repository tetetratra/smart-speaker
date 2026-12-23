package actions_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/features/actions"
)

func TestListActionNamesAndShowDetailsThroughRegistry(t *testing.T) {
	runtime, reg, records := setup(t)
	created := call(t, reg, "register_action", map[string]any{
		"name": "inspect_only", "description": "実行せずに定義を確認する",
		"parameters": `{"type":"object","properties":{},"additionalProperties":false}`,
		"script":     "throw new Error('実行してはいけません');", "ai_callable": false,
	})
	if created["error"] != nil {
		t.Fatal(created)
	}
	listed := call(t, reg, "list_actions", map[string]any{})["actions"].([]any)
	foundCustom, foundBuiltin := false, false
	for _, value := range listed {
		name, ok := value.(string)
		if !ok {
			t.Fatalf("名前以外が一覧に含まれています: %#v", value)
		}
		foundCustom = foundCustom || name == "inspect_only"
		foundBuiltin = foundBuiltin || name == "set_whiteboard"
	}
	if !foundCustom || !foundBuiltin {
		t.Fatal(listed)
	}

	shown := call(t, reg, "show_action", map[string]any{"name": "inspect_only"})
	if !reflect.DeepEqual(shown["action"], created["action"]) {
		t.Fatalf("登録した定義と詳細が一致しません: %#v", shown)
	}
	for _, builtin := range reg.Builtins() {
		if builtin.Name != "set_whiteboard" {
			continue
		}
		raw, _ := json.Marshal(builtin)
		var expected map[string]any
		if err := json.Unmarshal(raw, &expected); err != nil {
			t.Fatal(err)
		}
		if shown := call(t, reg, "show_action", map[string]any{"name": builtin.Name}); !reflect.DeepEqual(shown["action"], expected) {
			t.Fatal(shown)
		}
	}
	if len(*records) != 0 || len(runtime.Store.List()) != 1 {
		t.Fatal("詳細取得で処理を実行または保存内容を変更しました")
	}
	// 返されたIDで既存の編集・削除経路につなげられる。
	id := shown["action"].(map[string]any)["id"]
	if deleted := call(t, reg, "delete_action", map[string]any{"id": id}); deleted["error"] != nil {
		t.Fatal(deleted)
	}
	if result := call(t, reg, "show_action", map[string]any{"name": "inspect_only"}); result["error"] == nil {
		t.Fatal("削除済みのアクションを取得しました", result)
	}
}

func TestShowActionRejectsMissingAndUnknownNames(t *testing.T) {
	_, reg, _ := setup(t)
	for _, args := range []map[string]any{
		{}, {"name": ""}, {"name": "missing"}, {"name": "set_white"}, {"name": 1}, {"unknown": "set_whiteboard"},
	} {
		if result := call(t, reg, "show_action", args); result["error"] == nil {
			t.Fatalf("不正な名前指定を受け付けました: %#v -> %#v", args, result)
		}
	}
}

func TestListActionsReturnsEmptyNamesArray(t *testing.T) {
	store, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	tool := &actions.Tool{Runtime: &actions.Runtime{Store: store}, Operation: "list_actions"}
	out, err := tool.Run(context.Background(), map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(out)
	if string(raw) != `{"actions":[]}` {
		t.Fatal(string(raw))
	}
}
