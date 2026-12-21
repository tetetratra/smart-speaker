package screenupdates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/theme"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

func TestResourceOriginUsesPublicHostWithoutForwardedHeaders(t *testing.T) {
	for _, tc := range []struct {
		host, origin string
		ok           bool
	}{
		{"speaker.example", "https://speaker.example", true},
		{"127.0.0.1:8081", "http://127.0.0.1:8081", true},
		{"localhost:8081", "http://localhost:5173", true},
		{"speaker.example", "https://other.example", false},
		{"speaker.example", "", false},
		{"localhost:8081", "http://other.example:5173", false},
	} {
		r := httptest.NewRequest("GET", "http://"+tc.host+"/ws/theme", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-Forwarded-Host", "other.example")
		if got := acceptsResourceOrigin(r); got != tc.ok {
			t.Errorf("%s %q: %v", tc.host, tc.origin, got)
		}
	}
}

func TestForeignOriginNeverSubscribesButExistingThemeProtocolStillWorks(t *testing.T) {
	store, err := theme.NewStore(filepath.Join(t.TempDir(), "theme.json"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	called := make(chan struct{}, 1)
	RegisterWS(mux, store, nil, map[string]plugin.WatchResource{"fixture": func(ctx context.Context, notify func(bool)) { called <- struct{}{}; notify(true); <-ctx.Done() }})
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/theme", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://other.example"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	for _, mode := range []string{"light", "dark"} {
		if mode == "dark" {
			if err := wsjson.Write(ctx, conn, map[string]string{"type": "watch_resource", "resource": "fixture"}); err != nil {
				t.Fatal(err)
			}
			if err := wsjson.Write(ctx, conn, map[string]string{"type": "set_theme", "mode": mode}); err != nil {
				t.Fatal(err)
			}
		}
		var got map[string]any
		if err := wsjson.Read(ctx, conn, &got); err != nil || got["mode"] != mode {
			t.Fatal(got, err)
		}
	}
	select {
	case <-called:
		t.Fatal("別オリジンの画面に購読させている")
	default:
	}
}

func TestScreenWatchesOnlySelectedResourceAndStopsOnDisconnect(t *testing.T) {
	store, err := theme.NewStore(filepath.Join(t.TempDir(), "theme.json"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	stopped := make(chan struct{}, 2)
	RegisterWS(mux, store, nil, map[string]plugin.WatchResource{"fixture": func(ctx context.Context, notify func(bool)) { notify(true); <-ctx.Done(); stopped <- struct{}{} }})
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/theme", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {server.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	readType := func(want string) {
		t.Helper()
		var got map[string]any
		if err := wsjson.Read(ctx, conn, &got); err != nil || got["type"] != want {
			t.Fatal(got, err)
		}
	}
	watch := func(key string) {
		t.Helper()
		if err := wsjson.Write(ctx, conn, map[string]string{"type": "watch_resource", "resource": key}); err != nil {
			t.Fatal(err)
		}
	}
	waitStopped := func() {
		t.Helper()
		select {
		case <-stopped:
		case <-ctx.Done():
			t.Fatal("前の画面の購読が残りました")
		}
	}
	readType("theme")
	watch("fixture")
	readType("resource_update")
	watch("")
	waitStopped()
	watch("fixture")
	readType("resource_update")
	conn.CloseNow()
	waitStopped()
}
