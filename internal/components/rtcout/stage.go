package rtcout

import (
	"context"

	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
	opus "gopkg.in/hraban/opus.v2"
)

const (
	webrtcSampleRate = 48000
	opusFrameMs      = 20
)

type Config struct {
	// Display は、会話の音声を受け持つ端末。その端末にだけ送る。nil なら全端末に送る。
	Display *display.Store
}

// NewStage は送信時刻の調整を終えた一フレームだけを圧縮・送信する。
// 待機音声を内部に蓄積せず、受け取り直後の世代フィルターを有効にする。
func NewStage(cfg Config) (*graph.Stage, error) {
	s := &stage{sinks: map[string]*peerSink{}, display: cfg.Display}
	s.node = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event)}
	s.node.Run = s.run
	s.node.CloseFn = func() error { close(s.node.Upstream); return nil }
	return s.node, nil
}

type stage struct {
	node                  *graph.Stage
	sinks                 map[string]*peerSink
	display               *display.Store
	lastItem              string
	lastGeneration        types.GenerationID
	lastPacket            types.PlaybackPoint
	lastPacketOK          bool
	itemSelectionRevision uint64
}

type peerSink struct {
	id           string
	playback     func() (uint32, uint32, bool)
	writer       types.RTCPeerOutputWriter
	encoder      *opus.Encoder
	opusChannels int
}

func (s *stage) run(ctx context.Context) {
	defer close(s.node.Downstream)
	for {
		e, ok := s.node.Receive(ctx)
		if !ok {
			return
		}
		switch ev := e.(type) {
		case types.EventRTCPeerOutputSink:
			p := ev.RTCPeerOutputSink
			s.handlePeerOutputSink(p)
		case types.EventAudioFrame:
			p := ev.AudioFrame
			if !s.sendFrame(p) {
				continue
			}
			var playback *types.PlaybackPoint
			if p.End && s.lastPacketOK && p.ItemID == s.lastItem && p.GenerationID == s.lastGeneration {
				s.lastPacketOK = false
				point := s.lastPacket
				id, rev := s.display.ActiveSelection()
				if id == point.PeerID && rev == point.SelectionRevision && rev == s.itemSelectionRevision {
					playback = &point
				}
			}
			// 履歴の送信実績はWebSocket通知の成功ではなく、音声トラックへの書き込み成功で記録する。
			select {
			case <-ctx.Done():
				return
			case s.node.Downstream <- types.EventAudioSent{AudioFrame: p, Playback: playback}:
			}
		}
	}
}
