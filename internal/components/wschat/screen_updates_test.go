package wschat

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/features/theme"
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

func TestForeignOriginNeverSubscribesButExistingThemeProtocolStillWorks(t *testing.T) {
	store, err := globalsettings.NewStore(globalsettings.Paths{Theme: filepath.Join(t.TempDir(), "theme.json")})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	called := make(chan struct{}, 1)
	NewStage(mux, nil, nil, "", screenupdates.Config{Settings: []screenupdates.Setting{theme.ScreenSetting(store, nil)}, Watches: map[string]screenupdates.WatchResource{"fixture": func(ctx context.Context, notify func(bool)) { called <- struct{}{}; notify(true); <-ctx.Done() }}}, nil)
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {"https://other.example"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	var version map[string]any
	if err := wsjson.Read(ctx, conn, &version); err != nil || version["type"] != "frontend_version" {
		t.Fatal(version, err)
	}
	for _, mode := range []string{"light", "dark"} {
		if mode == "dark" {
			if err := wsjson.Write(ctx, conn, map[string]string{"type": "watch_resource", "resource": "fixture"}); err != nil {
				t.Fatal(err)
			}
			if err := wsjson.Write(ctx, conn, map[string]string{"type": "set_theme", "mode": mode}); err != nil {
				t.Fatal(err)
			}
		}
		for {
			var got map[string]any
			if err := wsjson.Read(ctx, conn, &got); err != nil {
				t.Fatal(err)
			}
			if got["type"] == "theme" && got["mode"] == mode {
				break
			}
		}
	}
	select {
	case <-called:
		t.Fatal("別オリジンの画面に購読させている")
	default:
	}
}

func TestScreenWatchesOnlySelectedResourceAndStopsOnDisconnect(t *testing.T) {
	store, err := globalsettings.NewStore(globalsettings.Paths{Theme: filepath.Join(t.TempDir(), "theme.json")})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	stopped := make(chan struct{}, 2)
	NewStage(mux, nil, nil, "", screenupdates.Config{Settings: []screenupdates.Setting{theme.ScreenSetting(store, nil)}, Watches: map[string]screenupdates.WatchResource{"fixture": func(ctx context.Context, notify func(bool)) { notify(true); <-ctx.Done(); stopped <- struct{}{} }}}, nil)
	server := httptest.NewServer(mux)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {server.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	var version map[string]any
	if err := wsjson.Read(ctx, conn, &version); err != nil || version["type"] != "frontend_version" {
		t.Fatal(version, err)
	}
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
