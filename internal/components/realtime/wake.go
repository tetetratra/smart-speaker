package realtime

import (
	"context"

	"github.com/tetetratra/smart-speaker/internal/types"
)

func (s *stage) wakeRequired() bool {
	return s.cfg.WakeMode != nil && s.cfg.WakeMode.Snapshot().Required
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
	// 話し終わりが届かなくなるので、止めていた読み上げも再開する。
	s.cfg.Pause.Reset()
	s.pendingRequests = nil
	s.rotate(ctx)
	return true
}

// refreshWakeConversationはまどろみ・半覚醒を反映し、音声入力を止める場合にtrueを返す。
// 会話中の開始・終了では接続を作り直さず、終了時だけクラウド側の未確定の音声を捨てる。
func (s *stage) refreshWakeConversation() bool {
	gated := s.cfg.WakeMode != nil && s.cfg.WakeMode.Snapshot().Gated()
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
		// 話し終わりや書き起こしが届かなくなるので、止めていた読み上げも再開する。
		s.cfg.Pause.Reset()
		s.awaitingInputCommit = ""
	}
	return gated
}

// noticeAwake は、タップなどで半覚醒になったことに気づいたら、会話の時計を進める。
// タップしただけで話さなかったときも、会話の時計がまどろみに戻せるようにするため。
// 接続の張り直しとは別に、前の見回りの状態と比べる。
func (s *stage) noticeAwake(ctx context.Context) {
	awake := s.cfg.WakeMode != nil && s.cfg.WakeMode.Snapshot().Awake
	if awake && !s.awake {
		s.emit(ctx, types.EventConversationActive{})
	}
	s.awake = awake
}
