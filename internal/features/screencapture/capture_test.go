package screencapture

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
)

func TestCaptureRoutesThroughSharedSelection(t *testing.T) {
	devices := display.NewStore()
	store := NewSessions(devices)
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
	if err := devices.SelectFeature(display.Screen, devices.Routes("").Devices[1].ID); err != nil {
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

func TestScreenAndCameraPermissionsAndRequestsAreIndependent(t *testing.T) {
	devices := display.NewStore()
	store := NewSessions(devices)
	devices.Register("both", "both", "両方")
	devices.Register("camera", "camera", "カメラだけ")
	type sentMessage struct {
		id      string
		payload map[string]any
	}
	sent := make(chan sentMessage, 10)
	join := func(id string, f display.Feature) {
		store.JoinFeature(id, f, func(_ context.Context, m map[string]any) bool { sent <- sentMessage{id, m}; return true })
	}
	permit := func(id, prefix string, allowed bool) {
		b, _ := json.Marshal(map[string]any{"enabled": allowed})
		store.Handle(t.Context(), id, prefix+"_permission", b)
		msg := <-sent
		if msg.payload["enabled"] != allowed {
			t.Fatal(msg)
		}
	}
	join("both", display.Screen)
	join("both", display.Camera)
	join("camera", display.Camera)
	permit("both", "screen_capture", true)
	if _, err := store.CaptureFeature(t.Context(), display.Camera); err == nil {
		t.Fatal("画面の許可を流用した")
	}
	permit("both", "camera_capture", true)
	permit("camera", "camera_capture", true)
	if err := devices.SelectFeature(display.Camera, devices.Routes("").Devices[1].ID); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	finish := make(chan error, 1)
	go func() { _, err := store.CaptureFeature(ctx, display.Camera); finish <- err }()
	msg := <-sent
	if msg.id != "both" || msg.payload["type"] != "camera_capture_request" {
		t.Fatal(msg)
	}
	b, _ := json.Marshal(map[string]any{"request_id": msg.payload["request_id"], "error": "frame_timeout"})
	// 別種類・別端末から同じrequest_idの結果を送ってもカメラの取得要求は完了しない。
	store.Handle(ctx, "both", "screen_capture_result", b)
	store.Handle(ctx, "camera", "camera_capture_result", b)
	select {
	case <-finish:
		t.Fatal("別の種別・端末の結果を受理した")
	default:
	}
	permit("both", "camera_capture", false)
	if err := <-finish; err == nil {
		t.Fatal("許可解除後も取得要求が成功した")
	}
	if devices.Resolve(display.Screen) != "both" || devices.Resolve(display.Camera) != "camera" || devices.Routes("").Features[display.Camera].Selected != "" {
		t.Fatal(devices.Routes(""))
	}
}

func TestCaptureToolRequiresUserAndCancelsOnTurnEnd(t *testing.T) {
	devices := display.NewStore()
	store := NewSessions(devices)
	devices.Register("camera", "camera", "Camera")
	sent := make(chan map[string]any, 5)
	store.JoinFeature("camera", display.Camera, func(_ context.Context, m map[string]any) bool { sent <- m; return true })
	store.Handle(t.Context(), "camera", "camera_capture_permission", []byte(`{"enabled":true}`))
	<-sent
	tool := Tool{Sessions: store, Feature: display.Camera}
	if _, err := tool.Run(t.Context(), map[string]any{}); err == nil {
		t.Fatal("本人操作でない撮影が許可された")
	}
	select {
	case <-sent:
		t.Fatal("拒否された要求を送信した")
	default:
	}
	ended := make(chan struct{})
	ctx := execution.WithUserInitiated(t.Context(), ended)
	done := make(chan error, 1)
	go func() { _, err := tool.Run(ctx, map[string]any{}); done <- err }()
	request := <-sent
	if request["type"] != "camera_capture_request" || request["deadline"] == nil {
		t.Fatal(request)
	}
	close(ended)
	select {
	case msg := <-sent:
		if msg["type"] != "camera_capture_cancel" || msg["request_id"] != request["request_id"] {
			t.Fatal(msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("取消が送信されなかった")
	}
	if err := <-done; err == nil {
		t.Fatal("終了した依頼が成功した")
	}
}
