package generationfilter

import (
	"context"

	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/generation"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// queue は取り出し時に正本の世代を確認し、応答出力の旧世代を捨てる。
type queue struct {
	graph.Queue
	store *generation.Store
}

func (q *queue) Pop(ctx context.Context) (types.Event, bool) {
	for {
		e, ok := q.Queue.Pop(ctx)
		if !ok {
			return nil, false
		}
		id, has := types.EventGeneration(e)
		if !has || q.store.IsCurrent(types.GenerationID(id)) {
			return e, true
		}
	}
}

// Attach はステージの受信キューを世代フィルター付きキューで包む。
// 設定はグラフを動かす前に行う。
func Attach(stage *graph.Stage, store *generation.Store) {
	stage.Input = &queue{Queue: stage.Input, store: store}
}
