package wschat

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/screencapture"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

func TestCaptureDeviceSelectionToolUpdatesWebSocketAndCaptureRoute(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	devices := display.NewStore()
	capture := screencapture.NewSessions(devices)
	mux := http.NewServeMux()
	stage := NewStage(mux, devices, nil, "", screenupdates.Config{}, capture)
	stage.Run(ctx)
	defer stage.CloseFn()
	server := httptest.NewServer(mux)
	defer server.Close()
	const safari = "Mozilla/5.0 (iPhone; CPU iPhone OS 27_0 like Mac OS X) AppleWebKit/605.1.15 Version/27.0 Mobile/15E148 Safari/604.1"
	connect := func(name string) *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", &websocket.DialOptions{HTTPHeader: http.Header{"User-Agent": {safari}, "Origin": {server.URL}, "Cookie": {"display_name=" + name}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		return conn
	}
	readUntil := func(conn *websocket.Conn, match func(map[string]any) bool) map[string]any {
		t.Helper()
		for {
			var msg map[string]any
			if err := wsjson.Read(ctx, conn, &msg); err != nil {
				t.Fatal(err)
			}
			if match(msg) {
				return msg
			}
		}
	}
	send := func(conn *websocket.Conn, msg map[string]any) {
		t.Helper()
		if err := wsjson.Write(ctx, conn, msg); err != nil {
			t.Fatal(err)
		}
	}
	permit := func(conn *websocket.Conn, prefix string, enabled bool) {
		send(conn, map[string]any{"type": prefix + "_permission", "enabled": enabled})
		readUntil(conn, func(msg map[string]any) bool { return msg["type"] == prefix+"_status" && msg["enabled"] == enabled })
	}
	older := connect("older")
	defer older.CloseNow()
	permit(older, "screen_capture", true)
	permit(older, "camera_capture", true)
	newer := connect("newer")
	defer newer.CloseNow()
	permit(newer, "screen_capture", true)
	permit(newer, "camera_capture", true)
	// 同じ接続で音声をON/OFFしても、カメラと画面の許可は維持される。
	voice := func(kind string) {
		t.Helper()
		send(newer, map[string]any{"type": kind, "sdp": "test"})
		select {
		case event := <-stage.Downstream:
			signal, ok := event.(types.EventRTCSignal)
			if !ok || signal.Type != kind {
				t.Fatalf("unexpected voice signal: %#v", event)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	screenID, cameraID := devices.Resolve(display.Screen), devices.Resolve(display.Camera)
	voice("webrtc.offer")
	if devices.Resolve(display.Voice) == "" {
		t.Fatal("voice not registered")
	}
	voice("webrtc.close")
	if devices.Resolve(display.Voice) != "" || devices.Resolve(display.Screen) != screenID || devices.Resolve(display.Camera) != cameraID {
		t.Fatal("closing voice changed capture permissions or retained voice")
	}
	voice("webrtc.offer")
	if devices.Resolve(display.Voice) == "" {
		t.Fatal("voice not re-registered")
	}
	voice("webrtc.close")
	executor := execution.New(map[string]tools.Handler{
		"list_camera_devices":          &display.CaptureDeviceTool{Store: devices, Feature: display.Camera, ReadOnly: true},
		"select_camera_device":         &display.CaptureDeviceTool{Store: devices, Feature: display.Camera},
		"list_screen_capture_devices":  &display.CaptureDeviceTool{Store: devices, Feature: display.Screen, ReadOnly: true},
		"select_screen_capture_device": &display.CaptureDeviceTool{Store: devices, Feature: display.Screen},
		"capture_camera":               screencapture.Tool{Sessions: capture, Feature: display.Camera},
		"capture_screen":               screencapture.Tool{Sessions: capture, Feature: display.Screen},
	})
	userCtx := execution.WithUserInitiated(ctx)
	invoke := func(name, args string) types.ToolResultRecord {
		return executor.Execute(userCtx, types.ToolRequest{Name: name, Arguments: json.RawMessage(args)})
	}
	if r := invoke("select_camera_device", `{"name":"older"}`); strings.Contains(string(r.Output), `"error"`) || len(r.ImageURLs) != 0 {
		t.Fatal(r)
	}
	readUntil(newer, func(msg map[string]any) bool {
		if msg["type"] != "displays" {
			return false
		}
		raw, _ := json.Marshal(msg["device_routes"])
		var r display.Routes
		if json.Unmarshal(raw, &r) != nil {
			return false
		}
		for _, d := range r.Devices {
			if d.Name == "older" {
				return r.Features[display.Camera].Selected == d.ID && r.Features[display.Camera].Active == d.ID && r.Features[display.Screen].Selected == ""
			}
		}
		return false
	})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 16, 16)), nil); err != nil {
		t.Fatal(err)
	}
	encoded := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	getImage := func(name, prefix string, target *websocket.Conn) {
		t.Helper()
		done := make(chan types.ToolResultRecord, 1)
		go func() { done <- invoke(name, "{}") }()
		request := readUntil(target, func(msg map[string]any) bool { return msg["type"] == prefix+"_request" })
		send(target, map[string]any{"type": prefix + "_result", "request_id": request["request_id"], "image": encoded})
		select {
		case r := <-done:
			if len(r.ImageURLs) != 1 || r.ImageURLs[0] != encoded {
				t.Fatal("選択した端末から取得できない", r.Output)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	getImage("capture_camera", "camera_capture", older)
	getImage("capture_screen", "screen_capture", newer)
	if r := invoke("select_screen_capture_device", `{"name":"older"}`); strings.Contains(string(r.Output), `"error"`) {
		t.Fatal(r)
	}
	getImage("capture_screen", "screen_capture", older)
	permit(older, "camera_capture", false)
	getImage("capture_camera", "camera_capture", newer)
	getImage("capture_screen", "screen_capture", older)
}
