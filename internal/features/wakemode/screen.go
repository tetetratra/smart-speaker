package wakemode

import (
	"context"
	"encoding/json"

	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
)

// ScreenSetting はまどろみ設定の変更と、半覚醒の開始・終了を画面に配信する。
func (s *Store) ScreenSetting(operations screenoperation.Recorder) screenupdates.Setting {
	return screenupdates.Setting{
		StateType: "wake_mode", CommandType: "set_wake_mode", ResultType: "wake_mode_result",
		Subscribe: s.Subscribe,
		Snapshot: func() map[string]any {
			state := s.Snapshot()
			return map[string]any{"required": state.Required, "awake": state.Awake}
		},
		Apply: func(ctx context.Context, data json.RawMessage) string {
			var request struct {
				Required *bool `json:"required"`
			}
			if json.Unmarshal(data, &request) != nil || request.Required == nil {
				return "set_wake_modeのrequiredにtrueまたはfalseを指定してください"
			}
			if _, err := s.SetRequired(*request.Required); err != nil {
				return "まどろみ設定を保存できませんでした"
			}
			label := "無効"
			if *request.Required {
				label = "有効"
			}
			operations.Record(ctx, "まどろみ変更", "まどろみモードを"+label+"にした。")
			return ""
		},
	}
}
