package generation

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestAttachPassesOnlyCurrentGeneration(t *testing.T) {
	store := NewStore()
	store.Next() // 1
	store.Next() // 2
	st := &graph.Stage{}
	AttachFilter(st, store)

	if st.EnqueueHook == nil {
		t.Fatal("投入フックが設定されていません")
	}
	ctx := context.Background()
	current := types.EventTimelineItem{TimelineItem: types.TimelineItem{GenerationID: 2}}
	stale := types.EventTimelineItem{TimelineItem: types.TimelineItem{GenerationID: 1}}
	noGeneration := types.EventRealtimeStatus{RealtimeStatus: types.RealtimeStatus{Status: "connecting"}}
	if !st.ReceiveFilters[0](ctx, current) {
		t.Fatal("現在の世代の event が捨てられました")
	}
	if st.ReceiveFilters[0](ctx, stale) {
		t.Fatal("古い世代の event が通りました")
	}
	if !st.ReceiveFilters[0](ctx, noGeneration) {
		t.Fatal("世代を持たない event が捨てられました")
	}
}

func TestFilterChecksAfterBlockedHandoff(t *testing.T) {
	st := &graph.Stage{Upstream: make(chan types.Event)}
	store := NewStore()
	store.Next()
	AttachFilter(st, store)
	old := types.EventTimelineItem{TimelineItem: types.TimelineItem{GenerationID: 1}}
	started := make(chan struct{})
	go func() {
		close(started)
		st.Upstream <- old
		st.Upstream <- types.EventTimelineItem{TimelineItem: types.TimelineItem{GenerationID: 2}}
	}()
	<-started
	store.Next()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	e, ok := st.Receive(ctx)
	if !ok || e.(types.EventTimelineItem).TimelineItem.GenerationID != 2 {
		t.Fatal(e, ok)
	}
}

// 到着済みの最新世代を維持し、遅れて来た旧世代だけを拒否する。
// 履歴や制御イベントは世代を持っていても破棄対象にしない。
func TestEnqueueDropsStaleResultsAndPreservesOtherEvents(t *testing.T) {
	store := NewStore()
	stage := &graph.Stage{}
	AttachFilter(stage, store)
	q := eventqueue.New(stage.EnqueueHook)
	stale := types.EventTimelineItem{TimelineItem: types.TimelineItem{GenerationID: 1}}
	for i := 0; i < 10000; i++ {
		q.Push(stale)
	}
	control := types.EventRealtimeStatus{RealtimeStatus: types.RealtimeStatus{Status: "connected"}}
	history := types.EventConversationRecordAdded{ConversationInput: types.ConversationInput{ID: "history", Record: types.ConversationRecord{GenerationID: 1}}}
	current := types.EventTimelineItem{TimelineItem: types.TimelineItem{GenerationID: 2}}
	end := types.EventAgentTimelineEnd{AgentTimelineEnd: types.AgentTimelineEnd{GenerationID: 2}}
	q.Push(control)
	q.Push(history)
	q.Push(current)
	q.Push(stale)
	q.Push(end)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, want := range []types.Event{control, history, current, end} {
		got, ok := q.Pop(ctx)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatal(got, ok, want)
		}
	}
	// キューが空になっても最新世代を忘れず、遅延結果を拒否する。
	q.Push(stale)
	timeout, stop := context.WithTimeout(ctx, 20*time.Millisecond)
	defer stop()
	if got, ok := q.Pop(timeout); ok {
		t.Fatal("遅れて届いた旧世代が残っています", got)
	}
	q.Push(current)
	if got, ok := q.Pop(ctx); !ok || !reflect.DeepEqual(got, current) {
		t.Fatal(got, ok)
	}
}

func TestEnqueueHookStateIsIndependentForEachStage(t *testing.T) {
	store := NewStore()
	a, b := &graph.Stage{}, &graph.Stage{}
	AttachFilter(a, store)
	AttachFilter(b, store)
	newest := types.EventAudioFrame{AudioFrame: types.AudioFrame{GenerationID: 2}}
	old := types.EventAudioFrame{AudioFrame: types.AudioFrame{GenerationID: 1}}
	a.EnqueueHook(nil, newest)
	if _, accept := b.EnqueueHook(nil, old); !accept {
		t.Fatal("別のキューの最新世代が混ざりました")
	}
}
