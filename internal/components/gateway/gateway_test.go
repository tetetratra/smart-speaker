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
		if err := g.Deliver(ctx, types.ConversationInput{Record: types.ConversationRecord{ID: id}}); err != nil {
			t.Fatal(err)
		}
	}
	go g.Stage().Run(ctx)
	for _, want := range []string{"first", "second"} {
		{
			e, queueOK := g.Stage().Output.Pop(ctx)
			if !queueOK {
				t.Fatal("イベントが流れません")
			}
			input, ok := e.(types.EventConversationInput)
			if !ok || input.Record.ID != want || input.ModelShouldRespond {
				t.Fatal(e)
			}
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
