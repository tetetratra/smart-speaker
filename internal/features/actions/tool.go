package actions

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

var Operations = []string{"list_actions", "register_action", "update_action", "delete_action"}

type Tool struct {
	Runtime   *Runtime
	Operation string
}

func (t *Tool) OmitFromPastHistory() bool { return t.Operation == "list_actions" }

func (t *Tool) Name() string { return t.Operation }
func (t *Tool) Definition() map[string]any {
	properties := map[string]any{}
	required := []string{}
	add := func(name, typ, description string) {
		properties[name] = map[string]any{"type": typ, "description": description}
		required = append(required, name)
	}
	if t.Operation == "update_action" || t.Operation == "delete_action" {
		add("id", "string", "対象の自作アクションのID。list_actionsで確認する。")
	}
	if t.Operation == "register_action" || t.Operation == "update_action" {
		add("name", "string", "64文字以内の関数名。英数字とアンダースコアを使い、数字開始、予約語、登録済みの名前を避ける。")
		add("description", "string", "用途と、どのようなときに呼ぶかの説明。")
		add("parameters", "string", "引数のJSON Schemaを表すJSON文字列。typeはobject。例: {\"type\":\"object\",\"properties\":{},\"additionalProperties\":false}")
		add("script", "string", "同期JavaScriptの関数本体。引数はargsで受け取り、JSONオブジェクトをreturnする。他のアクションは名前で直接呼ぶ。例: return set_whiteboard({content: args.text}); Promiseは使えない。")
		add("ai_callable", "boolean", "頭脳AIの直接呼び出し候補に公開するならtrue。falseでも他のアクションやスケジュールから呼べる。")
	}
	descriptions := map[string]string{"list_actions": "内蔵ツールと自作アクションを一覧します。自作の編集・削除前にはID、引数定義、スクリプトを確認してください。", "register_action": "再利用するJavaScriptのアクションを追加します。スケジュールの登録はregister_scheduleを使います。", "update_action": "自作アクションの定義全体を更新します。名前を変えると、その名前で呼んでいたスクリプトは動かなくなるので、呼び出し元も更新してください。", "delete_action": "自作アクションを削除します。呼び出し元のスクリプトは自動では変更されません。内蔵ツールは削除できません。"}
	return map[string]any{"type": "function", "name": t.Name(), "description": descriptions[t.Operation], "parameters": map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}, "strict": true}
}
func (t *Tool) Run(_ context.Context, args map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var input struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Parameters  string `json:"parameters"`
		Script      string `json:"script"`
		AICallable  bool   `json:"ai_callable"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&input); err != nil {
		return nil, err
	}
	switch t.Operation {
	case "list_actions":
		return map[string]any{"actions": t.Runtime.List()}, nil
	case "register_action", "update_action":
		if t.Operation == "update_action" && input.ID == "" {
			return nil, fmt.Errorf("idを指定してください")
		}
		if t.Operation == "register_action" && input.ID != "" {
			return nil, fmt.Errorf("追加時にidは指定できません")
		}
		a, err := t.Runtime.Store.Save(input.ID, Spec{Name: input.Name, Description: input.Description, Parameters: json.RawMessage(input.Parameters), Script: input.Script, AICallable: input.AICallable})
		if err != nil {
			return nil, err
		}
		return map[string]any{"action": a}, nil
	case "delete_action":
		if err := t.Runtime.Store.Delete(input.ID); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true}, nil
	}
	return nil, fmt.Errorf("未対応の操作: %s", t.Operation)
}
