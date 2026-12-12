// Package playbackvolume は、接続中の全端末で共通の再生音量を扱うプラグイン。
//
// AI ツール set_playback_volume・get_playback_volume と、画面との同期用の WebSocket（/ws/playback-volume）を持つ。
// 音量はデータの置き場所（Deps.DataDir）の playback-volume.json に保存し、再起動後も引き継ぐ。
// 倍率は画面側で音声に掛ける（web/src/plugins/playbackvolume）。
package playbackvolume

import (
	"net/http"
	"path/filepath"

	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/tools"
)

// Plugin は再生音量のプラグイン。
type Plugin struct {
	store      *Store
	operations screenoperation.Recorder
}

// New は再生音量のプラグインを作る。deps.DataDir が空なら、音量をファイルに保存しない。
func New(deps plugin.Deps) (*Plugin, error) {
	store := &Store{}
	if deps.DataDir != "" {
		var err error
		if store, err = NewStore(filepath.Join(deps.DataDir, "playback-volume.json")); err != nil {
			return nil, err
		}
	}
	return &Plugin{store: store, operations: screenoperation.New(deps.Deliver)}, nil
}

func (p *Plugin) Name() string { return "playbackvolume" }

func (p *Plugin) Tools() []tools.Handler {
	return []tools.Handler{&Tool{Store: p.store}, &GetTool{Store: p.store}}
}

func (p *Plugin) RegisterHTTP(mux *http.ServeMux) {
	registerWebSocket(mux, p.store, p.operations)
}
