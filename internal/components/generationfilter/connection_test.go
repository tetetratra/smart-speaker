package generationfilter

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/generation"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestReceiveUsesStoreAtDequeueAndPreservesOtherEvents(t *testing.T) {
	store := generation.NewStore()
	store.Next()
	st := &graph.Stage{Input: eventqueue.New[types.Event]()}
	Attach(st, store)
	// 受信を止めたまま旧世代をため、再開前に正本の世代だけを進める。
	for i := 0; i < 10000; i++ {
		st.Input.Push(types.EventTimelineItem{TimelineItem: types.TimelineItem{GenerationID: 1}})
	}
	sink := types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{PeerID: "peer"}}
	record := types.EventConversationRecordAdded{ConversationRecord: types.ConversationRecord{ID: "history", GenerationID: 1}}
	st.Input.Push(sink)
	st.Input.Push(record)
	store.Next()
	current := types.EventTimelineItem{TimelineItem: types.TimelineItem{GenerationID: 2}}
	st.Input.Push(current)
	// 新世代が通った後も、遅れて届いた旧世代は通さない。
	st.Input.Push(types.EventTimelineItem{TimelineItem: types.TimelineItem{GenerationID: 1}})
	st.Input.Push(current)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, want := range []types.Event{sink, record, current, current} {
		got, ok := st.Receive(ctx)
		if !ok || !reflect.DeepEqual(got, want) {
			t.Fatal(got, ok, want)
		}
	}
}

func TestReceiveAfterWaitingUsesUpdatedGeneration(t *testing.T) {
	store := generation.NewStore()
	store.Next()
	st := &graph.Stage{Input: eventqueue.New[types.Event]()}
	Attach(st, store)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result := make(chan types.Event, 1)
	go func() { e, _ := st.Receive(ctx); result <- e }()
	store.Next()
	st.Input.Push(types.EventAudioFrame{AudioFrame: types.AudioFrame{GenerationID: 1}})
	st.Input.Push(types.EventAudioFrame{AudioFrame: types.AudioFrame{GenerationID: 2}})
	select {
	case e := <-result:
		if e.(types.EventAudioFrame).GenerationID != 2 {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal("新世代が届かない")
	}
}

func TestOnlyStaleEventsWaitUntilCanceled(t *testing.T) {
	store := generation.NewStore()
	store.Next()
	store.Next()
	st := &graph.Stage{Input: eventqueue.New[types.Event]()}
	Attach(st, store)
	st.Input.Push(types.EventAudioFrame{AudioFrame: types.AudioFrame{GenerationID: 1}})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if e, ok := st.Receive(ctx); ok || e != nil {
		t.Fatal(e, ok)
	}
}
