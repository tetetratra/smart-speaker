package browser

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/display"

	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

func connect(t *testing.T, server *httptest.Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/browser", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{"chrome-extension://aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.CloseNow() })
	var ready map[string]any
	if err := wsjson.Read(ctx, c, &ready); err != nil {
		t.Fatal(err)
	}
	if ready["type"] != "browser_ready" {
		t.Fatalf("準備通知: %v", ready)
	}
	return c
}
func request(t *testing.T, c *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var req map[string]any
	if err := wsjson.Read(ctx, c, &req); err != nil {
		t.Fatal(err)
	}
	return req
}
func answer(t *testing.T, c *websocket.Conn, id any, result map[string]any) {
	t.Helper()
	if err := wsjson.Write(t.Context(), c, map[string]any{"type": "browser_result", "id": id, "result": result}); err != nil {
		t.Fatal(err)
	}
}
func invoke(p *Plugin, ctx context.Context) <-chan reply {
	result := make(chan reply, 1)
	go func() { out, err := p.call(ctx, "browser_snapshot", map[string]any{}); result <- reply{out, err} }()
	return result
}
func TestLatestConnectionAndDisconnect(t *testing.T) {
	p := New()
	mux := http.NewServeMux()
	p.RegisterHTTP(mux)
	server := httptest.NewServer(mux)
	defer server.Close()
	before, _ := json.Marshal(p.Tools()[0].(tool).Definition())
	if _, err := p.call(t.Context(), "browser_snapshot", nil); err == nil {
		t.Fatal("操作先不在が成功した")
	}
	older := connect(t, server)
	newer := connect(t, server)
	after, _ := json.Marshal(p.Tools()[0].(tool).Definition())
	if string(before) != string(after) {
		t.Fatal("接続でツール定義が変化した")
	}
	pending := invoke(p, t.Context())
	req := request(t, newer)
	// 別接続からIDだけを知っても、実行中の操作を完了できない。
	answer(t, older, req["id"], map[string]any{"source": "wrong"})
	answer(t, newer, req["id"], map[string]any{"source": "newest"})
	if got := <-pending; got.err != nil || got.result["source"] != "newest" {
		t.Fatalf("最新接続への配送: %+v", got)
	}
	pending = invoke(p, t.Context())
	request(t, newer)
	newer.CloseNow()
	if got := <-pending; got.err == nil || !strings.Contains(got.err.Error(), "不明") {
		t.Fatalf("切断時の結果: %+v", got)
	}
	// 途中の操作を振り替えず、次の新しい操作だけを残った接続へ送る。
	pending = invoke(p, t.Context())
	req = request(t, older)
	answer(t, older, req["id"], map[string]any{"source": "older"})
	if got := <-pending; got.err != nil || got.result["source"] != "older" {
		t.Fatalf("切断後の配送: %+v", got)
	}
}
func TestExpiredResultAndFixedDefinitions(t *testing.T) {
	p := New()
	mux := http.NewServeMux()
	p.RegisterHTTP(mux)
	server := httptest.NewServer(mux)
	defer server.Close()
	c := connect(t, server)
	ctx, cancel := context.WithCancel(t.Context())
	pending := invoke(p, ctx)
	req := request(t, c)
	cancel()
	if got := <-pending; got.err == nil {
		t.Fatal("取消後に成功した")
	}
	answer(t, c, req["id"], map[string]any{"late": true})
	pending = invoke(p, t.Context())
	next := request(t, c)
	answer(t, c, next["id"], map[string]any{"current": true})
	if got := <-pending; got.err != nil || got.result["current"] != true {
		t.Fatalf("遅延結果の混入: %+v", got)
	}
	if len(p.Tools()) != 8 {
		t.Fatal("固定8ツールでない")
	}
}
func TestRejectWebsiteOrigin(t *testing.T) {
	p := New()
	for _, origin := range []string{"", "https://example.com", "chrome-extension://not-an-id"} {
		req := httptest.NewRequest("GET", "/ws/browser", nil)
		req.Header.Set("Origin", origin)
		rw := httptest.NewRecorder()
		p.handle(rw, req)
		if rw.Code != http.StatusForbidden {
			t.Fatalf("Origin %q: %d", origin, rw.Code)
		}
	}
}

func TestManualDeviceRoutingAndAutomaticReset(t *testing.T) {
	p := New()
	mux := http.NewServeMux()
	p.RegisterHTTP(mux)
	server := httptest.NewServer(mux)
	defer server.Close()
	older := connect(t, server)
	newer := connect(t, server)
	routes := p.devices.Routes("")
	if len(routes.Devices) != 2 {
		t.Fatal(routes)
	}
	chosen := routes.Devices[1].ID
	if err := p.devices.SelectFeature(display.Browser, chosen); err != nil {
		t.Fatal(err)
	}
	pending := invoke(p, t.Context())
	req := request(t, older)
	answer(t, older, req["id"], map[string]any{"source": "older"})
	if got := <-pending; got.err != nil || got.result["source"] != "older" {
		t.Fatal(got)
	}
	older.CloseNow()
	deadline := time.Now().Add(time.Second)
	for p.devices.Routes("").Features[display.Browser].Selected != "" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if p.devices.Routes("").Features[display.Browser].Selected != "" {
		t.Fatal("手動選択が残った")
	}
	pending = invoke(p, t.Context())
	req = request(t, newer)
	answer(t, newer, req["id"], map[string]any{"source": "newer"})
	if got := <-pending; got.err != nil || got.result["source"] != "newer" {
		t.Fatal(got)
	}
}
