package gateway

import (
	"context"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// 送り口はグラフの空きを待たず、届いた順にイベントとしてグラフへ流す。
func TestDeliverFlowsAsEventsInOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	g := New()
	for _, id := range []string{"first", "second"} {
		if err := g.Deliver(ctx, types.ConversationInput{ID: id, Record: types.ConversationRecord{}}); err != nil {
			t.Fatal(err)
		}
	}
	go g.Stage().Run(ctx)
	for _, want := range []string{"first", "second"} {
		select {
		case e := <-g.Stage().Downstream:
			input, ok := e.(types.EventConversationDelivery)
			if !ok || input.ConversationInput.ID != want || input.ModelShouldRespond {
				t.Fatal(e)
			}
		case <-ctx.Done():
			t.Fatal("イベントが流れません")
		}
	}
}

func TestDeliverRejectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := New().Deliver(ctx, types.ConversationInput{}); err == nil {
		t.Fatal("取り消された context でも受け付けました")
	}
}
