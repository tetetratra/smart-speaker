// Package conversationclock は会話の時計。最後に相手に向けた合図（EventConversationActive）があってから
// 一定時間たったら、登録した処理（セッションの張り直し・まどろみに戻す・メモリ化）を呼ぶ。
//
// 会話が続いているかを、用途ごとに別々の時計で測ると、独り言やテレビの声でも会話が続いているとみなされ、
// 何で時計が進むのかも用途ごとに違って分かりにくくなる。そこで時計をここに1つだけ置き、
// 振り分けが相手にすると判定した発話と、タップでの半覚醒、リマインダーからの話しかけで進める。用途ごとに違うのは待つ長さだけにする。
package conversationclock

import (
	"context"
	"time"

	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// QuietAction は、最後の合図から After() だけたったら行う処理。After() が0なら、合図のたびにすぐ行う。
// 呼ぶのは1回の静かな間につき1回だけで、やり直さない。受け取る側は冪等にする。
// 呼ばれたときはその間に会話がなかったので、応答中かどうかは確かめなくてよい。
type QuietAction interface {
	After() time.Duration
	Run(ctx context.Context)
}

type Config struct {
	Actions  []QuietAction
	OnActive func(source, recordID string)
}

type stage struct {
	node *graph.Stage
	cfg  Config
}

func NewStage(cfg Config) *graph.Stage {
	s := &stage{cfg: cfg}
	s.node = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), Run: s.run, CloseFn: func() error { return nil }}
	return s.node
}

// fired は、どの処理のタイマーが、何回目の合図のあとに切れたかを表す。
type fired struct {
	action int
	round  uint64
}

func (s *stage) run(ctx context.Context) {
	defer close(s.node.Downstream)
	// 入口が閉じて抜けるときも、切れたタイマーが送り先を待ち続けないよう、ctx を取り消す。
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	active := make(chan types.EventConversationActive)
	go func() {
		defer close(active)
		for {
			e, ok := s.node.Receive(ctx)
			if !ok {
				return
			}
			if event, ok := e.(types.EventConversationActive); ok {
				select {
				case active <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	// round は合図の回数。合図のたびにタイマーをかけ直すので、前の合図のタイマーが遅れて届いたら捨てる。
	var round uint64
	timers := make([]*time.Timer, len(s.cfg.Actions))
	defer func() {
		for _, t := range timers {
			if t != nil {
				t.Stop()
			}
		}
	}()
	expired := make(chan fired)
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-active:
			if !ok {
				return
			}
			if s.cfg.OnActive != nil {
				s.cfg.OnActive(event.Source, event.RecordID)
			}
			round++
			for i, action := range s.cfg.Actions {
				if timers[i] != nil {
					timers[i].Stop()
					timers[i] = nil
				}
				if action.After() <= 0 {
					action.Run(ctx)
					continue
				}
				f := fired{action: i, round: round}
				timers[i] = time.AfterFunc(action.After(), func() {
					select {
					case expired <- f:
					case <-ctx.Done():
					}
				})
			}
		case f := <-expired:
			if f.round != round {
				continue
			}
			timers[f.action] = nil
			s.cfg.Actions[f.action].Run(ctx)
		}
	}
}
