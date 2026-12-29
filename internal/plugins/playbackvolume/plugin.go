// Package playbackvolume は、接続中の全端末で共通の再生音量を扱うプラグイン。
//
// AI ツール set_playback_volume・get_playback_volume と、会話 WebSocket を使った画面との同期を持つ。
// 音量はデータの置き場所（Deps.DataDir）の playback-volume.json に保存し、再起動後も引き継ぐ。
// 倍率は画面側で音声に掛ける（web/src/plugins/playbackvolume）。
package playbackvolume

import (
	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
	"github.com/tetetratra/smart-speaker/internal/tools"
)

// Plugin は再生音量のプラグイン。
type Plugin struct {
	store      *globalsettings.Store
	operations screenoperation.Recorder
}

// New は本体で共有するグローバル設定を使う再生音量プラグインを作る。
func New(deps plugin.Deps, settings *globalsettings.Store) *Plugin {
	return &Plugin{store: settings, operations: screenoperation.New(deps.Deliver)}
}

func (p *Plugin) Name() string { return "playbackvolume" }

func (p *Plugin) Tools() []tools.Handler {
	return []tools.Handler{&Tool{Store: p.store}, &GetTool{Store: p.store}}
}
