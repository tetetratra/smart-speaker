package eventqueue

import (
	"context"
	"testing"
)

func TestQueueAcceptsWhileConsumerBlocked(t *testing.T) {
	q := New[int](nil)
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

// フックのないキューはFIFOのまま、フック付きなら値の採否と待機列の整理を委譲する。
func TestEnqueueHookChangesPendingAndRejectsInput(t *testing.T) {
	q := New(func(items []int, value int) ([]int, bool) {
		if value < 0 {
			return items, false
		}
		if value == 0 {
			return nil, true
		}
		return items, true
	})
	q.Push(1)
	q.Push(2)
	q.Push(-1)
	if v, ok := q.Pop(context.Background()); !ok || v != 1 {
		t.Fatal(v, ok)
	}
	q.Push(0)
	if v, ok := q.Pop(context.Background()); !ok || v != 0 {
		t.Fatal(v, ok)
	}
	if len(q.items) != 0 {
		t.Fatal("待機列の整理が反映されていません", q.items)
	}
}
