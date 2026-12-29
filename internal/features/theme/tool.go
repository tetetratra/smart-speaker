package theme

import (
	"context"
	"fmt"

	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

// Toolは画面の色を切り替える。主にスケジュールから toolcall("set_theme", {mode: "dark"}) のように呼ぶ。
type Tool struct{ Store *globalsettings.Store }

func (t *Tool) Name() string { return "set_theme" }

func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	for key := range args {
		if key != "mode" {
			return nil, fmt.Errorf("未対応の引数: %s", key)
		}
	}
	mode, _ := args["mode"].(string)
	if err := t.Store.SetTheme(mode); err != nil {
		return nil, err
	}
	return map[string]any{"mode": mode}, nil
}

func (t *Tool) Definition() map[string]any {
	return map[string]any{
		"type":        "function",
		"tags":        []string{"システム"},
		"name":        t.Name(),
		"description": "ユーザーの依頼または登録済みスケジュールに従って、すべての画面の色をライト（light）かダーク（dark）に切り替えます。",
		"parameters": map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"mode": map[string]any{"type": "string", "enum": []string{globalsettings.Light, globalsettings.Dark}}},
			"required":             []string{"mode"},
			"additionalProperties": false,
		},
	}
}
