package graph

import (
	"context"
	"sync"

	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	types "github.com/tetetratra/smart-speaker/internal/types"
)

const DefaultChannelBufferSize = 64

// Stage represents an executable node in the graph with upstream/downstream channels.
type Stage struct {
	Upstream   chan types.Event
	Downstream chan types.Event
	Run        func(context.Context)
	CloseFn    func() error
	// EnqueueHook は受信待ちのキューへ値を積む前に適用する。
	EnqueueHook eventqueue.EnqueueHook[types.Event]
	// ReceiveFilters は最後の受け渡し後、処理開始前に接続部分で先頭から順に適用する。
	// どれかが false を返したイベントは捨てる。通すまで待つ（ステージの受信を止める）ものもある。
	ReceiveFilters []func(context.Context, types.Event) bool
	closeOnce      sync.Once
}

// Close invokes the stage's close handler once.
func (s *Stage) Close() error {
	if s == nil {
		return nil
	}
	var err error
	s.closeOnce.Do(func() {
		if s.CloseFn != nil {
			err = s.CloseFn()
		} else if s.Upstream != nil {
			close(s.Upstream)
		}
	})
	return err
}

// Receive はチャネルから受け取った直後にフックを適用し、通過した値を処理へ渡す。
func (s *Stage) Receive(ctx context.Context) (types.Event, bool) {
	for {
		select {
		case <-ctx.Done():
			return nil, false
		case e, ok := <-s.Upstream:
			if !ok {
				return nil, false
			}
			if s.accept(ctx, e) {
				return e, true
			}
		}
	}
}

// accept は ReceiveFilters を順に適用し、すべて通したかを返す。
func (s *Stage) accept(ctx context.Context, e types.Event) bool {
	for _, filter := range s.ReceiveFilters {
		if !filter(ctx, e) {
			return false
		}
	}
	return true
}
