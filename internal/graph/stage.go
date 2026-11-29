package graph

import (
	"context"
	"sync"

	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// Queue はイベントの投入と、ctx で停止できる取り出しを提供する。
type Queue interface {
	Push(types.Event)
	Pop(context.Context) (types.Event, bool)
}

// Stage はグラフが接続する入出力キューと、処理・リソース解放を持つ。
// キューは閉じず、処理の停止には Run に渡した ctx を使う。
type Stage struct {
	Name      string
	Input     Queue
	Output    *eventqueue.Queue[types.Event]
	Run       func(context.Context)
	CloseFn   func() error
	closeOnce sync.Once
}

// Close はリソース解放を一度だけ実行する。
func (s *Stage) Close() error {
	if s == nil {
		return nil
	}
	var err error
	s.closeOnce.Do(func() {
		if s.CloseFn != nil {
			err = s.CloseFn()
		}
	})
	return err
}

// Receive は受信キューから直接取り出す。
func (s *Stage) Receive(ctx context.Context) (types.Event, bool) { return s.Input.Pop(ctx) }

// Send は処理待ちに巻き込まれずに出力キューへ投入する。
func (s *Stage) Send(ctx context.Context, e types.Event) bool {
	if ctx.Err() != nil {
		return false
	}
	s.Output.Push(e)
	return true
}
