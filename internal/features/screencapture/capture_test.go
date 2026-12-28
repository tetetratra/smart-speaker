package screencapture

import (
	"context"
	"encoding/json"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"testing"
	"time"
)

func TestCaptureRoutesThroughSharedSelection(t *testing.T) {
	devices := display.NewStore()
	store := NewStore(devices)
	type message struct {
		id      string
		payload map[string]any
	}
	sent := make(chan message, 10)
	for _, id := range []string{"older", "newer"} {
		devices.Register(id, id, id)
		store.Join(id, func(_ context.Context, m map[string]any) bool { sent <- message{id, m}; return true })
		store.Handle(t.Context(), id, "screen_capture_permission", []byte(`{"enabled":true}`))
		<-sent
	}
	invoke := func(expected string) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() { _, err := store.Capture(ctx); done <- err }()
		select {
		case msg := <-sent:
			if msg.id != expected || msg.payload["type"] != "screen_capture_request" {
				t.Fatal(msg)
			}
			// 検証用の結果エラーでも、指定した接続の返答だけを受け取ることを確かめる。
			data, _ := json.Marshal(map[string]any{"request_id": msg.payload["request_id"], "error": "frame_timeout"})
			store.Handle(ctx, expected, "screen_capture_result", data)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		if err := <-done; err == nil {
			t.Fatal("エラー応答を成功扱いした")
		}
	}
	invoke("newer")
	if err := devices.SelectFeature(display.Screen, devices.Routes("").Devices[0].ID); err != nil {
		t.Fatal(err)
	}
	invoke("older")
	store.Handle(t.Context(), "older", "screen_capture_permission", []byte(`{"enabled":false}`))
	<-sent
	if devices.Routes("").Features[display.Screen].Selected != "" {
		t.Fatal("許可解除時に自動へ戻らない")
	}
	invoke("newer")
}
