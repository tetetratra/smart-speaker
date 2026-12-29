package globalstate

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tetetratra/smart-speaker/internal/tools"
)

var Operations = []string{"list_global_states", "get_global_state", "set_global_state", "delete_global_state"}

type Tool struct {
	Store     *Store
	Operation string
}

func (t *Tool) Name() string { return t.Operation }

func (t *Tool) Definition() map[string]any {
	props := map[string]any{}
	required := []string{}
	description := "グローバル状態は、ユーザーや自作アクションが明示的に管理する任意の共有JSON値です。再起動後も残ります。長期メモリとは別で、自動的にAIへ渡されません。"
	switch t.Operation {
	case "list_global_states":
		description += "保存済みのキー、値、更新日時を一覧します。"
	case "get_global_state":
		description += "指定したキーの現在値を返します。未登録ならfound=falseです。JSONのnullが保存されている場合はfound=trueです。"
	case "set_global_state":
		description += "指定したキーの値を追加・置換します。比較と更新を一体で行い、値が変わったときだけchanged=trueを返します。同じ値なら更新日時も変わりません。"
	case "delete_global_state":
		description += "指定したキーの値を削除します。未登録ならdeleted=falseです。"
	}
	if t.Operation != "list_global_states" {
		props["key"] = map[string]any{"type": "string", "description": "状態を識別するキー"}
		required = append(required, "key")
	}
	if t.Operation == "set_global_state" {
		// 任意のJSON値を受け付けるため、値の型・プロパティを固定しない。
		props["value"] = map[string]any{"description": "保存する任意のJSON値（文字列・数値・真偽値・null・配列・オブジェクト）"}
		required = append(required, "value")
	}
	if t.Operation == "set_global_state" || t.Operation == "delete_global_state" {
		description += "ユーザーの依頼または許可に沿って操作してください。認証情報や秘密情報は保存しないでください。"
	}
	return map[string]any{"type": "function", "name": t.Name(), "tags": []string{"システム", "グローバル状態"}, "description": description,
		"strict": t.Operation != "set_global_state", "parameters": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}

func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for k := range args {
		if k == "key" && t.Operation != "list_global_states" || k == "value" && t.Operation == "set_global_state" {
			continue
		}
		return nil, fmt.Errorf("未対応の引数: %s", k)
	}
	if t.Operation == "list_global_states" {
		return map[string]any{"states": t.Store.Snapshot()}, nil
	}
	key, ok := args["key"].(string)
	if !ok {
		return nil, fmt.Errorf("keyを文字列で指定してください")
	}
	if err := validateKey(key); err != nil {
		return nil, err
	}
	switch t.Operation {
	case "get_global_state":
		r, found := t.Store.Get(key)
		if !found {
			return map[string]any{"found": false, "state": nil}, nil
		}
		return map[string]any{"found": true, "state": r}, nil
	case "set_global_state":
		v, ok := args["value"]
		if !ok {
			return nil, fmt.Errorf("valueを指定してください")
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		result, err := t.Store.Set(key, raw)
		if err != nil {
			return nil, err
		}
		return map[string]any{"state": result.State, "previous": result.Previous, "changed": result.Changed}, nil
	case "delete_global_state":
		deleted, err := t.Store.Delete(key)
		if err != nil {
			return nil, err
		}
		return map[string]any{"deleted": deleted}, nil
	default:
		return nil, fmt.Errorf("未対応の操作: %s", t.Operation)
	}
}

var _ tools.Handler = (*Tool)(nil)
