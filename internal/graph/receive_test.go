package graph_test

import (
	"context"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestBlockedAudioDestinationDoesNotBlockControlDelivery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	source := &graph.Stage{Name: "source", Output: eventqueue.New[types.Event](), Run: func(context.Context) {}}
	audio := &graph.Stage{Name: "busy-audio", Input: eventqueue.New[types.Event](), Run: func(context.Context) {}}
	control := &graph.Stage{Name: "control", Input: eventqueue.New[types.Event](), Run: func(context.Context) {}}
	g := graph.New()
	a, b, c := g.AddNode(source), g.AddNode(audio), g.AddNode(control)
	g.Connect(a, b, types.EventResponseText{})
	g.Connect(a, c, types.EventGenerationChanged{})
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	source.Send(ctx, types.EventResponseText{ResponseText: types.ResponseText{GenerationID: 1, Text: "待機する音声"}})
	source.Send(ctx, types.EventGenerationChanged{GenerationChanged: types.GenerationChanged{GenerationID: 2}})
	if _, ok := control.Receive(ctx); !ok {
		t.Fatal("音声待ちで制御通知が止まった")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("終了できない")
	}
}
