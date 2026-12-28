package display

import (
	"context"
	"fmt"
)

// Tool は、会話の音声を受け持つ端末を確認する（ReadOnly）・切り替えるツール。
type Tool struct {
	Store    *Store
	ReadOnly bool
}

func (t *Tool) Name() string {
	if t.ReadOnly {
		return "list_display"
	}
	return "select_display"
}

func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	if t.ReadOnly {
		if len(args) > 0 {
			return nil, fmt.Errorf("引数は指定しません")
		}
		return t.result(), nil
	}
	for key := range args {
		if key != "name" {
			return nil, fmt.Errorf("未対応の引数: %s", key)
		}
	}
	name, _ := args["name"].(string)
	if name == "" {
		return nil, fmt.Errorf("nameに端末名を指定してください")
	}
	if err := t.Store.Select(name); err != nil {
		return nil, err
	}
	return t.result(), nil
}

func (t *Tool) result() map[string]any {
	displays := []map[string]any{}
	for _, d := range t.Store.Snapshot() {
		displays = append(displays, map[string]any{"name": d.Name, "active": d.Active})
	}
	return map[string]any{"displays": displays}
}

func (t *Tool) Definition() map[string]any {
	props := map[string]any{}
	required := []string{}
	description := "接続中の端末の名前と、会話の音声（マイク入力と読み上げ）を受け持っている端末（active）を確認します。"
	if !t.ReadOnly {
		description = "ユーザーに頼まれたとき、会話の音声（マイク入力と読み上げ）を受け持つ端末を切り替えます。受け持つ端末は常に1台で、ほかの端末は接続したまま音声だけ止まります。選択中の端末が利用できなくなったら自動選択に戻ります。nameには接続中の端末の名前を指定します。名前がわからなければ、先にlist_displayで確認してください。切り替えたあとの返答は「切り替えたよ」など一言で十分です。"
		props = map[string]any{"name": map[string]any{"type": "string"}}
		required = []string{"name"}
	}
	return map[string]any{"type": "function", "tags": []string{"会話", "システム"}, "name": t.Name(), "description": description, "parameters": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}
