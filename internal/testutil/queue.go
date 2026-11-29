package testutil

import (
	"context"
	"testing"
	"time"
)

// Receive はイベントを待ち、届かなければテストを失敗させる。
func Receive[T any](t testing.TB, q interface {
	Pop(context.Context) (T, bool)
}) T {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	e, ok := q.Pop(ctx)
	if !ok {
		t.Fatal("キューの取り出しがタイムアウトしました")
	}
	return e
}
