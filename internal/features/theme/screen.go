package theme

import (
	"context"
	"encoding/json"

	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
)

// ScreenSetting は、画面へのテーマの配信と画面からの設定変更をつなぐ。
func (s *Store) ScreenSetting(operations screenoperation.Recorder) screenupdates.Setting {
	return screenupdates.Setting{
		StateType: "theme", CommandType: "set_theme", ResultType: "theme_result",
		Subscribe: s.Subscribe,
		Snapshot:  func() map[string]any { return map[string]any{"mode": s.Mode()} },
		Apply: func(ctx context.Context, data json.RawMessage) string {
			var request struct {
				Mode string `json:"mode"`
			}
			if json.Unmarshal(data, &request) != nil || s.SetMode(request.Mode) != nil {
				return "テーマを保存できませんでした"
			}
			operations.Record(ctx, "テーマ変更", "テーマを「"+request.Mode+"」に変更した。")
			return ""
		},
	}
}
