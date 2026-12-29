package actions

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

var Operations = []string{"list_actions", "show_action", "register_action", "update_action", "delete_action", "eval_js"}

type Tool struct {
	Runtime   *Runtime
	Operation string
}

func (t *Tool) Name() string { return t.Operation }
func (t *Tool) Definition() map[string]any {
	properties := map[string]any{}
	required := []string{}
	add := func(name, typ, description string) {
		properties[name] = map[string]any{"type": typ, "description": description}
		required = append(required, name)
	}
	if t.Operation == "update_action" || t.Operation == "delete_action" {
		add("id", "string", "対象の自作アクションのID。show_actionで確認する。")
	}
	if t.Operation == "show_action" {
		add("name", "string", "詳細を確認するアクションの正確な名前。list_actionsで確認する。")
	}
	if t.Operation == "eval_js" {
		add("script", "string", "同期JavaScriptの関数本体。登録済みアクションと同じくJSONオブジェクトをreturnする。他のアクションは名前とJSONオブジェクトの引数で直接呼ぶ。例: return { total: [1, 2, 3].reduce((a, b) => a + b, 0) }; Promiseは使えない。")
	}
	if t.Operation == "register_action" || t.Operation == "update_action" {
		add("name", "string", "64文字以内の関数名。英数字とアンダースコアを使い、数字開始、予約語、登録済みの名前を避ける。")
		add("description", "string", "用途と、どのようなときに呼ぶかの説明。")
		add("short_description", "string", "一覧に表示する、行うことを表す簡潔な説明。時刻は含めない。")
		properties["tags"] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "一覧の絞り込みに使うタグ。不要なら空配列を指定する。編集時は既存のタグも含める。"}
		required = append(required, "tags")
		add("parameters", "string", "引数のJSON Schemaを表すJSON文字列。typeはobject。例: {\"type\":\"object\",\"properties\":{},\"additionalProperties\":false}")
		add("script", "string", "同期JavaScriptの関数本体。引数はargsで受け取り、JSONオブジェクトをreturnする。他のアクションは名前で直接呼ぶ。例: return set_whiteboard({blocks: [{type: \"markdown\", text: args.text}]}); Promiseは使えない。")
		add("ai_callable", "boolean", "頭脳AIの直接呼び出し候補に公開するならtrue。falseでも他のアクションやスケジュールから呼べる。")
	}
	descriptions := map[string]string{"eval_js": "一度限りの同期JavaScriptを、登録せず既存アクションと同じ実行環境で実行します。計算・データ加工・複数の既存アクションを組み合わせる一時的な依頼に使います。繰り返し使う処理はregister_actionを使い、単一の操作は該当するツールを直接使います。アクションの引数はshow_actionで確認してください。最大30秒。", "list_actions": "内蔵ツールと自作アクションの名前だけを一覧します。引数や具体的な中身はshow_actionで確認してください。", "show_action": "指定した名前の内蔵ツールまたは自作アクションの詳細を取得します。ID、説明、簡潔な説明、タグ、引数定義、スクリプト、AIから直接呼べるかを確認できます。内蔵ツールのスクリプトは空です。自作の編集・削除前にはこのツールでIDと定義を確認してください。アクションの実行はしません。", "register_action": "再利用するJavaScriptのアクションを追加します。スケジュールに紐付ける場合はeventというobject型の唯一の必須引数を定義し、register_scheduleにアクションIDを指定します。", "update_action": "自作アクションの定義全体を更新します。名前を変えると、その名前で呼んでいたスクリプトは動かなくなるので、呼び出し元も更新してください。", "delete_action": "自作アクションを削除します。呼び出し元のスクリプトは自動では変更されません。内蔵ツールは削除できません。"}
	return map[string]any{"type": "function", "tags": []string{"システム", "アクション"}, "name": t.Name(), "description": descriptions[t.Operation], "parameters": map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}, "strict": true}
}
func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var input struct {
		ID               string   `json:"id"`
		Name             string   `json:"name"`
		Description      string   `json:"description"`
		ShortDescription string   `json:"short_description"`
		Tags             []string `json:"tags"`
		Parameters       string   `json:"parameters"`
		Script           string   `json:"script"`
		AICallable       bool     `json:"ai_callable"`
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&input); err != nil {
		return nil, err
	}
	switch t.Operation {
	case "eval_js":
		if len(args) != 1 || strings.TrimSpace(input.Script) == "" {
			return nil, fmt.Errorf("scriptのみを空でない文字列で指定してください")
		}
		return t.Runtime.runScript(ctx, input.Script, map[string]any{})
	case "list_actions":
		list := t.Runtime.List()
		names := make([]string, 0, len(list))
		for _, action := range list {
			names = append(names, action.Name)
		}
		return map[string]any{"actions": names}, nil
	case "show_action":
		if input.Name == "" {
			return nil, fmt.Errorf("nameを指定してください")
		}
		for _, action := range t.Runtime.List() {
			if action.Name == input.Name {
				return map[string]any{"action": action}, nil
			}
		}
		return nil, fmt.Errorf("アクションが見つかりません: %s", input.Name)
	case "register_action", "update_action":
		if t.Operation == "update_action" && input.ID == "" {
			return nil, fmt.Errorf("idを指定してください")
		}
		if t.Operation == "register_action" && input.ID != "" {
			return nil, fmt.Errorf("追加時にidは指定できません")
		}
		a, err := t.Runtime.Store.Save(input.ID, Spec{Name: input.Name, Description: input.Description, ShortDescription: input.ShortDescription, Tags: input.Tags, Parameters: json.RawMessage(input.Parameters), Script: input.Script, AICallable: input.AICallable})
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
