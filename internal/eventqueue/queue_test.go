package eventqueue

import (
	"context"
	"testing"
	"time"
)

func TestQueueAcceptsWhileConsumerBlocked(t *testing.T) {
	q := New[int]()
	for i := 0; i < 100000; i++ {
		q.Push(i)
	}
	for i := 0; i < 100000; i++ {
		v, ok := q.Pop(context.Background())
		if !ok || v != i {
			t.Fatal(i, v)
		}
	}
}

func TestCanceledPopRetainsQueuedItems(t *testing.T) {
	q := New[int]()
	q.Push(1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := q.Pop(ctx); ok {
		t.Fatal("キャンセル後に取り出した")
	}
	if v, ok := q.Pop(context.Background()); !ok || v != 1 {
		t.Fatal(v, ok)
	}
}

func TestEmptyQueueStopsOnCancellation(t *testing.T) {
	q := New[int]()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool, 1)
	go func() { _, ok := q.Pop(ctx); done <- ok }()
	cancel()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("空のキューから取り出した")
		}
	case <-time.After(time.Second):
		t.Fatal("キャンセルで終了しない")
	}
}
