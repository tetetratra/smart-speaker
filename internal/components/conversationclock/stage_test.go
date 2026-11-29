package conversationclock

import (
	"context"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// recordAction は、呼ばれた回数を数える処理。
type recordAction struct {
	after time.Duration
	runs  chan time.Time
}

func (a recordAction) After() time.Duration    { return a.after }
func (a recordAction) Run(ctx context.Context) { a.runs <- time.Now() }

// 合図のたびに After が0の処理はすぐ呼び、ほかの処理は最後の合図から After だけたったら1回だけ呼ぶ。
func TestRunsActionsAfterLastActive(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	now := recordAction{runs: make(chan time.Time, 10)}
	later := recordAction{after: 100 * time.Millisecond, runs: make(chan time.Time, 10)}
	node := NewStage(Config{Actions: []QuietAction{now, later}})
	go node.Run(ctx)

	first := time.Now()
	node.Upstream <- types.EventConversationActive{}
	<-now.runs
	// 途中で合図があれば、タイマーをかけ直す。
	time.Sleep(60 * time.Millisecond)
	second := time.Now()
	node.Upstream <- types.EventConversationActive{}
	<-now.runs
	select {
	case at := <-later.runs:
		if at.Sub(second) < 100*time.Millisecond {
			t.Fatal("最後の合図から待たずに呼びました", at.Sub(first), at.Sub(second))
		}
	case <-ctx.Done():
		t.Fatal("呼ばれません")
	}
	// 次の合図があるまでは、もう呼ばない。
	select {
	case <-later.runs:
		t.Fatal("同じ静かな間に2回呼びました")
	case <-time.After(250 * time.Millisecond):
	}
	// 合図以外のイベントでは時計を進めない。
	node.Upstream <- types.EventConversationRecordsUsed{}
	select {
	case <-now.runs:
		t.Fatal("合図以外で呼びました")
	case <-time.After(50 * time.Millisecond):
	}
}
