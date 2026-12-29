package theme

import (
	"context"
	"encoding/json"

	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

// ScreenSetting は、画面へのテーマの配信と画面からの設定変更をつなぐ。
func ScreenSetting(s *globalsettings.Store, operations screenoperation.Recorder) screenupdates.Setting {
	return screenupdates.Setting{
		StateType: "theme", CommandType: "set_theme", ResultType: "theme_result",
		Subscribe: s.SubscribeTheme,
		Snapshot:  func() map[string]any { return map[string]any{"mode": s.Theme()} },
		Apply: func(ctx context.Context, data json.RawMessage) string {
			var request struct {
				Mode string `json:"mode"`
			}
			if json.Unmarshal(data, &request) != nil || s.SetTheme(request.Mode) != nil {
				return "テーマを保存できませんでした"
			}
			operations.Record(ctx, "テーマ変更", "テーマを「"+request.Mode+"」に変更した。")
			return ""
		},
	}
}
