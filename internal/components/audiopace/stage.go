package audiopace

import (
	"context"
	"time"

	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// NewStage は受け入れた一フレームずつ送信時刻を進める。
// 待機音声全体の予定を積み上げず、タイマー処理の遅れも毎フレーム累積させない。
func NewStage() *graph.Stage {
	st := &graph.Stage{Name: "audiopace", Input: eventqueue.New[types.Event](), Output: eventqueue.New[types.Event]()}
	st.Run = func(ctx context.Context) {
		var next time.Time
		for {
			e, ok := st.Receive(ctx)
			if !ok {
				return
			}
			ev, ok := e.(types.EventAudioFrame)
			if !ok {
				continue
			}
			p := ev.AudioFrame
			now := time.Now()
			if next.IsZero() || now.Sub(next) > 100*time.Millisecond {
				next = now
			}
			// Opusの末尾パディングも含め、20ms未満の間隔で音声を先送りしない。
			duration := max(p.Duration, 20*time.Millisecond)
			if p.End {
				duration = 0
			}
			next = next.Add(duration)
			timer := time.NewTimer(max(0, time.Until(next)))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}

			if !st.Send(ctx, e) {
				return
			}
		}
	}
	return st
}
