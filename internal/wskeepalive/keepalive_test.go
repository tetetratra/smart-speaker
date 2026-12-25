package wskeepalive

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nhooyr.io/websocket"
)

func TestUnresponsivePeerIsClosedWithoutUnloadNotification(t *testing.T) {
	closed := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		stop := start(ctx, conn, 10*time.Millisecond, 20*time.Millisecond)
		defer stop()
		conn.Read(ctx)
		close(closed)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	// この接続ではReadを呼ばず、自動Pongを返さない。
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("無応答の接続が閉じられませんでした")
	}
}
