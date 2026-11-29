package realtime

import (
	"context"
	"time"
)

func (s *stage) wakeRequired() bool {
	return s.cfg.WakeMode != nil && s.cfg.WakeMode.Snapshot(time.Now()).Required
}

// 必須・不要の切替時はAPI接続も更新し、古い音声バッファやVAD通知を失効させる。
func (s *stage) refreshWakeMode(ctx context.Context) bool {
	required := s.wakeRequired()
	if required == s.wakeModeRequired {
		return false
	}
	s.wakeModeRequired = required
	s.wakeGated = required
	s.speaking = false
	s.pendingRequests = nil
	s.rotate(ctx)
	return true
}

// refreshWakeConversationはまどろみ・半覚醒を反映し、音声入力を止める場合にtrueを返す。
// 会話中の開始・終了では接続を作り直さず、終了時だけクラウド側の未確定の音声を捨てる。
func (s *stage) refreshWakeConversation() bool {
	gated := s.cfg.WakeMode != nil && s.cfg.WakeMode.Snapshot(time.Now()).Gated()
	if gated == s.wakeGated {
		return gated
	}
	s.wakeGated = gated
	if gated {
		if s.ready && s.transport != nil {
			s.transport.send(map[string]any{"type": "input_audio_buffer.clear"})
		}
		s.pendingAudio = nil
		s.speaking = false
		s.awaitingInputCommit = ""
	}
	return gated
}
