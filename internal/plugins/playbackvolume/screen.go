package playbackvolume

import (
	"context"
	"encoding/json"

	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
)

func (p *Plugin) ScreenSettings() []screenupdates.Setting {
	return []screenupdates.Setting{{
		StateType: "playback_volume", CommandType: "set_playback_volume",
		Subscribe: p.store.SubscribeVolume,
		Snapshot:  func() map[string]any { return map[string]any{"level": p.store.Volume()} },
		Apply: func(ctx context.Context, data json.RawMessage) string {
			var request struct {
				Level string `json:"level"`
			}
			if json.Unmarshal(data, &request) == nil {
				if _, ok := p.store.SetVolume(request.Level); ok {
					p.operations.Record(ctx, "音量変更", "再生音量を「"+request.Level+"」に変更した。")
				}
			}
			return ""
		},
	}}
}
