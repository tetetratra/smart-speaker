// Package gateway は、グラフの外とグラフの境目を受け持つ。
// Claude Code 連携・Web 検索の結果・外部イベントAPIなど、グラフの外で動く処理からの入力は、すべてここを通ってグラフへ入る。
package gateway

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// Deliver は、グラフの外から会話へ入力を1件届ける。
type Deliver func(context.Context, types.ConversationInput) error

// Gateway はグラフの外からの入力を受け取り、イベントとしてグラフへ流す。
// サービスはグラフのコンポーネントより先に作られるので、Gateway を先に作って Deliver を渡す。
type Gateway struct {
	node  *graph.Stage
	queue *eventqueue.Queue[types.Event]
}

func New() *Gateway {
	g := &Gateway{queue: eventqueue.New[types.Event](nil)}
	g.node = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), Run: g.run, CloseFn: func() error { return nil }}
	return g
}

// Stage はグラフに載せるコンポーネントを返す。
func (g *Gateway) Stage() *graph.Stage { return g.node }

// Deliver は入力をキューに積むだけで、グラフの空きを待たない。
func (g *Gateway) Deliver(ctx context.Context, input types.ConversationInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if input.ID == "" {
		input.ID = "input/" + uuid.NewString()
	}
	if input.CreatedAt.IsZero() {
		input.CreatedAt = time.Now()
	}
	return g.Publish(ctx, types.EventConversationDelivery{ConversationInput: input, ReplyTo: types.DeliveryReplyTo(ctx), Tier: types.DeliveryBrainTier(ctx), ScheduleMetadata: types.ScheduleMetadata(ctx)})
}

// Publish は履歴を経由しないイベントも同じキューへ積む。
func (g *Gateway) Publish(ctx context.Context, event types.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	g.queue.Push(event)
	return nil
}

func (g *Gateway) run(ctx context.Context) {
	defer close(g.node.Downstream)
	for {
		e, ok := g.queue.Pop(ctx)
		if !ok {
			return
		}
		select {
		case g.node.Downstream <- e:
		case <-ctx.Done():
			return
		}
	}
}
