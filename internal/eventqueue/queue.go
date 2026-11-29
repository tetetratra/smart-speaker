package eventqueue

import (
	"context"
	"sync"
)

// EnqueueHook は投入前に待機列を整理し、新しい値を追加するかを返す。
// キューのロック内で呼ばれる。items を変更してよいが、呼び出し後に保持・操作してはいけない。
type EnqueueHook[T any] func(items []T, value T) (pending []T, accept bool)

// Queue は後段の空き待ちに投入側を巻き込まない、容量無制限の待機列。
// 値の採否や待機列の整理は、注入されたフックに委譲する。
type Queue[T any] struct {
	mu      sync.Mutex
	items   []T
	enqueue EnqueueHook[T]
	wake    chan struct{}
}

func New[T any](enqueue EnqueueHook[T]) *Queue[T] {
	return &Queue[T]{enqueue: enqueue, wake: make(chan struct{}, 1)}
}

func (q *Queue[T]) Push(v T) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.enqueue != nil {
		pending, accept := q.enqueue(q.items, v)
		q.items = pending
		if !accept {
			return
		}
	}
	q.items = append(q.items, v)
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *Queue[T]) Pop(ctx context.Context) (T, bool) {
	for {
		if ctx.Err() != nil {
			var zero T
			return zero, false
		}
		q.mu.Lock()
		if len(q.items) > 0 {
			v := q.items[0]
			var zero T
			q.items[0] = zero
			q.items = q.items[1:]
			if len(q.items) == 0 {
				q.items = nil
			}
			q.mu.Unlock()
			return v, true
		}
		q.mu.Unlock()
		select {
		case <-ctx.Done():
			var zero T
			return zero, false
		case <-q.wake:
		}
	}
}
