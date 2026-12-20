package realtime

import (
	"context"
	"time"

	"github.com/tetetratra/smart-speaker/internal/types"
)

const (
	maxReconnectAttempts  = 8
	sessionSetupTimeout   = 15 * time.Second
	maxSetupResponses     = 16
	maxQueuedAudioFrames  = 256
	maxOfflineContextRows = 64
)

// reconnectState は接続が使えると分かるまでの再試行を数える。
// 初回は数えず、失敗したあと1、2、4、8、16、32、64、128秒待つ。
type reconnectState struct {
	attempts  int
	retrying  bool
	deadline  time.Time
	exhausted bool
}

func (r *reconnectState) canStart(now time.Time) bool {
	return !r.exhausted && (r.deadline.IsZero() || !now.Before(r.deadline))
}

func (r *reconnectState) started() {
	if !r.deadline.IsZero() {
		r.attempts++
		r.retrying = true
		r.deadline = time.Time{}
	}
}

func (r *reconnectState) failed(now time.Time) {
	r.retrying = false
	if r.attempts >= maxReconnectAttempts {
		r.exhausted = true
		r.deadline = time.Time{}
		return
	}
	r.deadline = now.Add(time.Second << r.attempts)
}

type reconnectDue time.Time

func (s *stage) connectionTime() time.Time {
	if s.connectionNow != nil {
		return s.connectionNow()
	}
	return time.Now()
}

func (s *stage) stopRetryTimer() {
	if s.retryTimer != nil {
		s.retryTimer.Stop()
		s.retryTimer = nil
	}
}

func (s *stage) armRetry(ctx context.Context) {
	s.stopRetryTimer()
	if len(s.peers) == 0 || s.reconnect.deadline.IsZero() || ctx.Err() != nil {
		return
	}
	deadline := s.reconnect.deadline
	s.retryTimer = time.AfterFunc(deadline.Sub(s.connectionTime()), func() {
		if ctx.Err() == nil {
			s.queue.Push(incoming{event: reconnectDue(deadline)})
		}
	})
}

func (s *stage) retryDue(ctx context.Context, deadline time.Time) {
	if len(s.peers) == 0 || s.reconnect.deadline.IsZero() || !s.reconnect.deadline.Equal(deadline) {
		return
	}
	if !s.connect(ctx) {
		s.armRetry(ctx)
	}
}

func (s *stage) cancelDial() {
	if s.dialCancel != nil {
		s.dialCancel()
		s.dialCancel = nil
	}
}

// pauseReconnect は最後の端末の切断や設定変更による切断を、APIエラーとして記録しない。
// ただし、再試行全体を初めから数え直したり、待機を飛ばしたりはしない。
func (s *stage) pauseReconnect() {
	s.stopRetryTimer()
	if s.reconnect.retrying {
		// 未完了で取り消した1回は失敗と数えず、同じ回の待機からやり直す。
		// 端末のつなぎ直しだけで初回の間隔には戻らない。
		s.reconnect.attempts--
		s.reconnect.failed(s.connectionTime())
	}
}

// 音声は遅れたまま全量保持しても役に立たない。接続切替でイベントループが待つ間も上限を守る。
func boundQueuedAudio(pending []incoming, next incoming) ([]incoming, bool) {
	if _, audio := next.event.(types.EventRTCPeerAudioFrame); !audio {
		return pending, true
	}
	if len(pending) < maxQueuedAudioFrames {
		return pending, true
	}
	n := 0
	for _, item := range pending {
		if _, audio := item.event.(types.EventRTCPeerAudioFrame); audio {
			n++
			if n >= maxQueuedAudioFrames {
				return pending, false
			}
		}
	}
	return pending, true
}
