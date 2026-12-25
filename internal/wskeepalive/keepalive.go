// Package wskeepalive は、常時接続の無応答を検知して読み取りループを終了させる。
package wskeepalive

import (
	"context"
	"time"

	"nhooyr.io/websocket"
)

// StartはReadと並行してPingする。返した関数を呼び、Pingの終了を待ってからConnを閉じる。
// PingのタイムアウトでReadも終了するため、後片付けのCloseとPing内部の切断を競合させない。
func Start(ctx context.Context, conn *websocket.Conn) func() {
	return start(ctx, conn, 30*time.Second, 10*time.Second)
}
func start(parent context.Context, conn *websocket.Conn, interval, timeout time.Duration) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() { defer close(done); run(ctx, conn, interval, timeout) }()
	return func() { cancel(); <-done }
}

func run(ctx context.Context, conn *websocket.Conn, interval, timeout time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(ctx, timeout)
			err := conn.Ping(pingCtx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
