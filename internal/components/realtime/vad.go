package realtime

import (
	"context"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func (s *stage) vadWindow() time.Duration {
	if s.cfg.WakeMode == nil {
		return wakemode.DefaultConversationTimeout
	}
	return s.cfg.WakeMode.Snapshot().ConversationTimeout
}

// selectInput は端末変更の前に配信した未確定音声を残さない。同じ端末に戻っても選択世代は変わる。
func (s *stage) selectInput(ctx context.Context) {
	active, revision := s.cfg.Display.ActiveSelection()
	if active == s.inputPeer && (s.vad == nil || revision == s.inputSelection) {
		return
	}
	if s.inputPeer != "" {
		s.discardInput()
	}
	s.inputPeer, s.inputSelection = active, revision
	s.publishVADWaiting(ctx)
}

func (s *stage) publishVADWaiting(ctx context.Context) {
	if s.vad == nil || s.cfg.Display == nil {
		return
	}
	peer := ""
	active, revision := s.cfg.Display.ActiveSelection()
	if s.ready && !s.wakeRequired() && s.vad.Waiting() && s.peers[active] && active == s.inputPeer && revision == s.inputSelection {
		peer = active
	}
	if peer == s.vadWaitingPeer {
		return
	}
	if s.vadWaitingPeer != "" {
		s.emit(ctx, types.EventVADWaiting{PeerID: s.vadWaitingPeer, Waiting: false})
	}
	s.vadWaitingPeer = peer
	if peer != "" {
		s.emit(ctx, types.EventVADWaiting{PeerID: peer, Waiting: true})
	}
}

func (s *stage) resetVAD() {
	if s.vad != nil {
		s.vad.Reset()
	}
}

func (s *stage) gateAudio(ctx context.Context, pcm []byte, now time.Time) []byte {
	if s.vad == nil || s.wakeModeRequired || !s.vad.Waiting() {
		return pcm
	}
	out := s.vad.Input(pcm, now, s.vadWindow())
	if len(out) != 0 {
		s.publishVADWaiting(ctx)
	}
	return out
}

func (s *stage) expireVAD(ctx context.Context, now time.Time) {
	if s.vad == nil || s.wakeModeRequired {
		return
	}
	unfinished := s.speaking || s.awaitingInputCommit != ""
	// 会話を確定した通知が届く直前なら、会話の時計が窓を延ばす時間を残す。
	busy := unfinished || s.voiceCurrent() && !s.voice.done || s.voiceDelivery != ""
	if !s.vad.Expire(now, busy, s.ready) {
		return
	}
	if unfinished {
		s.discardInput()
	} else if s.ready && s.transport != nil {
		// 待機へ戻る前の、まだ発話になっていない音を次の話の先頭につなげない。
		s.transport.send(map[string]any{"type": "input_audio_buffer.clear"})
		s.clearing++
	} else {
		s.pendingAudio = nil
	}
	s.publishVADWaiting(ctx)
}

// 接続待ちに入った音声はプリロールと短い後続だけに抑え、遅い接続に古い音を送り続けない。
func (s *stage) canQueueVADAudio(pcm []byte) bool {
	n := len(pcm)
	for _, pending := range s.pendingAudio {
		n += len(pending)
	}
	return n <= 6*openAIInputSampleRate*2
}
