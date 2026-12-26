package wakemode

import (
	"context"
	"fmt"
)

type Tool struct {
	Store    *Store
	ReadOnly bool
}

func (t *Tool) Name() string {
	if t.ReadOnly {
		return "get_wake_mode"
	}
	return "set_wake_mode"
}
func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	if t.ReadOnly {
		if len(args) > 0 {
			return nil, fmt.Errorf("引数は指定しません")
		}
		return map[string]any{"mode": t.Store.Snapshot()}, nil
	}
	// まどろみモードのオン・オフだけを切り替える。
	for key := range args {
		if key != "required" {
			return nil, fmt.Errorf("未対応の引数: %s", key)
		}
	}
	required, ok := args["required"].(bool)
	if !ok {
		return nil, fmt.Errorf("requiredにtrueまたはfalseを指定してください")
	}
	mode, err := t.Store.SetRequired(required)
	return map[string]any{"mode": mode}, err
}
func (t *Tool) Definition() map[string]any {
	props := map[string]any{}
	required := []string{}
	description := "まどろみモードのオン・オフと、タップ後の半覚醒状態を確認します。"
	if !t.ReadOnly {
		description = "ユーザーの依頼または登録済みスケジュールに従って、まどろみモードを切り替えます。required=trueではユーザーの発話に反応せず、画面のキャラクターエリアをタップすると半覚醒になり、通常どおり会話できます。最後の会話から3分でまどろみに戻ります。falseは通常モードです。発話しないよう指示されたスケジュールでは、変更の前後とも話さないでください。"
		props = map[string]any{"required": map[string]any{"type": "boolean"}}
		required = []string{"required"}
	}
	return map[string]any{"type": "function", "tags": []string{"会話", "システム"}, "name": t.Name(), "description": description, "parameters": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}
