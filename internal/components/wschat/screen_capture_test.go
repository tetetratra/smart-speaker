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

func TestCaptureUsesNewestPermittedSafariAndOnlyCurrentRequest(t *testing.T) {
	capture := screencapture.NewSessions()
	mux := http.NewServeMux()
	NewStage(mux, nil, nil, "", screenupdates.Config{}, capture)
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	read := func(conn *websocket.Conn) map[string]any {
		t.Helper()
		var msg map[string]any
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			t.Fatal(err)
		}
		return msg
	}
	send := func(conn *websocket.Conn, msg map[string]any) {
		t.Helper()
		if err := wsjson.Write(ctx, conn, msg); err != nil {
			t.Fatal(err)
		}
	}
	const safari = "Mozilla/5.0 (iPhone; CPU iPhone OS 27_0 like Mac OS X) AppleWebKit/605.1.15 Version/27.0 Mobile/15E148 Safari/604.1"
	connect := func(ua, origin string) *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", &websocket.DialOptions{HTTPHeader: http.Header{"User-Agent": {ua}, "Origin": {origin}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		read(conn)
		return conn
	}
	old := connect(safari, server.URL)
	newConn := connect(safari, server.URL)
	chrome := connect(safari+" CriOS/100", server.URL)
	otherOrigin := connect(safari, "https://other.example")
	permission := func(conn *websocket.Conn, enabled bool) {
		send(conn, map[string]any{"type": "screen_capture_permission", "enabled": enabled})
		if got := read(conn); got["type"] != "screen_capture_status" || got["enabled"] != enabled {
			t.Fatal(got)
		}
	}
	executor := execution.New(map[string]tools.Handler{"capture_screen": screencapture.Tool{Sessions: capture}})
	invoke := func() types.ToolResultRecord {
		return executor.Execute(execution.WithUserInitiated(ctx), types.ToolRequest{Name: "capture_screen", Arguments: json.RawMessage("{}")})
	}
	if result := invoke(); !strings.Contains(string(result.Output), "error") {
		t.Fatal("共有許可のない画面を取得した")
	}
	permission(newConn, true)
	permission(old, true) // 許可の順ではなく接続の順
	send(chrome, map[string]any{"type": "screen_capture_permission", "enabled": true})
	send(otherOrigin, map[string]any{"type": "screen_capture_permission", "enabled": true})
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 128, 128)), nil); err != nil {
		t.Fatal(err)
	}
	encoded := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	resultCh := make(chan types.ToolResultRecord, 1)
	go func() { resultCh <- invoke() }()
	request := read(newConn)
	if request["type"] != "screen_capture_request" {
		t.Fatal(request)
	}
	id := request["request_id"]
	send(old, map[string]any{"type": "screen_capture_result", "request_id": id, "image": encoded})
	send(newConn, map[string]any{"type": "screen_capture_result", "request_id": "unknown", "image": encoded})
	send(newConn, map[string]any{"type": "screen_capture_result", "request_id": id, "image": encoded})
	result := <-resultCh
	if len(result.ImageURLs) != 1 || result.ImageURLs[0] != encoded {
		t.Fatal("要求した画像が添付されなかった")
	}
	raw, _ := json.Marshal(result)
	if strings.Contains(string(raw), "data:image/") || strings.Contains(string(result.Output), "data:image/") {
		t.Fatal("画像を文書に残した")
	}
	go func() { resultCh <- invoke() }()
	request = read(newConn)
	permission(newConn, false)
	if result := <-resultCh; len(result.ImageURLs) != 0 || !strings.Contains(string(result.Output), "error") {
		t.Fatal("共有停止時にエラーにならなかった")
	}
	// 次の呼び出しでは許可済みの旧接続が選ばれる。
	go func() { resultCh <- invoke() }()
	request = read(old)
	send(old, map[string]any{"type": "screen_capture_result", "request_id": request["request_id"], "error": "frame_timeout"})
	if result := <-resultCh; len(result.ImageURLs) != 0 || !strings.Contains(string(result.Output), "時間切れ") {
		t.Fatal("取得失敗時の詳細が返らなかった、または画像が返った")
	}
	permission(old, false)
	if result := invoke(); !strings.Contains(string(result.Output), "error") {
		t.Fatal("同一オリジンSafari以外の端末を選んだ")
	}
}

func TestExtensionOriginAllowsOnlyExplicitCameraCapture(t *testing.T) {
	capture := screencapture.NewSessions()
	mux := http.NewServeMux()
	NewStage(mux, nil, nil, "", screenupdates.Config{}, capture)
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	connect := func(origin string) *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", &websocket.DialOptions{HTTPHeader: http.Header{"User-Agent": {"Mozilla/5.0 AppleWebKit/605.1.15 Version/27.0 Safari/604.1"}, "Origin": {origin}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		var msg map[string]any
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			t.Fatal(err)
		}
		return conn
	}
	send := func(conn *websocket.Conn, msg map[string]any) {
		t.Helper()
		if err := wsjson.Write(ctx, conn, msg); err != nil {
			t.Fatal(err)
		}
	}
	read := func(conn *websocket.Conn) map[string]any {
		t.Helper()
		var msg map[string]any
		if err := wsjson.Read(ctx, conn, &msg); err != nil {
			t.Fatal(err)
		}
		return msg
	}
	ext := connect("chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	other := connect("https://other.example")
	invalid := connect("chrome-extension://invalid")
	executor := execution.New(map[string]tools.Handler{
		"capture_camera": screencapture.Tool{Sessions: capture, Feature: display.Camera},
		"capture_screen": screencapture.Tool{Sessions: capture},
	})
	invoke := func(callCtx context.Context, name string) types.ToolResultRecord {
		return executor.Execute(callCtx, types.ToolRequest{Name: name, Arguments: json.RawMessage("{}")})
	}
	user := execution.WithUserInitiated(ctx)
	for _, conn := range []*websocket.Conn{other, invalid} {
		send(conn, map[string]any{"type": "camera_capture_permission", "enabled": true})
	}
	send(ext, map[string]any{"type": "screen_capture_permission", "enabled": true})
	if result := invoke(user, "capture_camera"); !strings.Contains(string(result.Output), "error") {
		t.Fatal("未許可のカメラを取得")
	}
	send(ext, map[string]any{"type": "camera_capture_permission", "enabled": true, "permission_id": 1})
	if msg := read(ext); msg["type"] != "camera_capture_status" || msg["enabled"] != true {
		t.Fatal(msg)
	}
	if result := invoke(ctx, "capture_camera"); !strings.Contains(string(result.Output), "error") {
		t.Fatal("本人依頼以外の取得を許可")
	}
	if result := invoke(user, "capture_screen"); !strings.Contains(string(result.Output), "error") {
		t.Fatal("拡張の画面共有を許可")
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 32, 32)), nil); err != nil {
		t.Fatal(err)
	}
	jpegURL := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	resultCh := make(chan types.ToolResultRecord, 1)
	go func() { resultCh <- invoke(user, "capture_camera") }()
	request := read(ext)
	if request["type"] != "camera_capture_request" {
		t.Fatal(request)
	}
	send(ext, map[string]any{"type": "camera_capture_result", "request_id": request["request_id"], "image": jpegURL})
	if result := <-resultCh; len(result.ImageURLs) != 1 || result.ImageURLs[0] != jpegURL {
		t.Fatal(result)
	}
	send(ext, map[string]any{"type": "camera_capture_permission", "enabled": false, "permission_id": 2})
	if msg := read(ext); msg["type"] != "camera_capture_status" || msg["enabled"] != false {
		t.Fatal(msg)
	}
	if result := invoke(user, "capture_camera"); !strings.Contains(string(result.Output), "error") {
		t.Fatal("停止後に画像を取得")
	}
}
