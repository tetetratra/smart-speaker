package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/app"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

func frontendFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{"index.html": "<!doctype html><html>画面</html>", "build-info.json": `{"version":"test-build"}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestWebUIRevalidatesHTMLByBuildVersion(t *testing.T) {
	mux := http.NewServeMux()
	version, err := registerWebUI(mux, frontendFixture(t))
	if err != nil || version != "test-build" {
		t.Fatalf("ビルド情報: %q, %v", version, err)
	}
	for _, path := range []string{"/app", "/settings", "/chat", "/actions", "/schedules", "/memory", "/history", "/usage", "/shell", "/whiteboard", "/whiteboard/", "/index.html"} {
		for _, cached := range []string{"", `"previous-build"`, `"test-build"`} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			if cached != "" {
				req.Header.Set("If-None-Match", cached)
				// 古いイメージへ戻しても、日時よりビルドIDで更新を判定する。
				req.Header.Set("If-Modified-Since", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
			}
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, req)
			want := http.StatusOK
			if cached == `"test-build"` {
				want = http.StatusNotModified
			}
			if path == "/index.html" {
				want = http.StatusMovedPermanently
			}
			if response.Code != want || response.Header().Get("Cache-Control") != "no-cache" || response.Header().Get("ETag") != `"test-build"` {
				t.Fatalf("%s キャッシュ=%s: status=%d headers=%v", path, cached, response.Code, response.Header())
			}
		}
	}
}

func TestWebUIRedirectsRootToApp(t *testing.T) {
	mux := http.NewServeMux()
	if _, err := registerWebUI(mux, frontendFixture(t)); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, path := range []string{"/", "/?ui=settings"} {
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, httptest.NewRequest(method, path, nil))
			if response.Code != http.StatusFound || response.Header().Get("Location") != "/app" || response.Header().Get("Cache-Control") != "no-cache" {
				t.Fatalf("%s %s: status=%d headers=%v", method, path, response.Code, response.Header())
			}
		}
	}
}

func TestWebUIRejectsMissingOrInvalidBuildMetadata(t *testing.T) {
	for _, content := range []string{"", "{", `{"version":""}`} {
		dir := frontendFixture(t)
		path := filepath.Join(dir, "build-info.json")
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if content != "" {
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := registerWebUI(http.NewServeMux(), dir); err == nil {
			t.Fatalf("不正なビルド情報を受け付けました: %q", content)
		}
	}
}

func TestHTTPServerSendsDeployedFrontendVersionOnEveryConnection(t *testing.T) {
	server, _, err := buildHTTPServer(app.Config{WebDistDir: frontendFixture(t)}, nil, runtimeServices{})
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server.Handler)
	defer httpServer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for i := 0; i < 2; i++ {
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+"/ws/chat", nil)
		if err != nil {
			t.Fatal(err)
		}
		var message map[string]any
		if err := wsjson.Read(ctx, conn, &message); err != nil {
			t.Fatal(err)
		}
		conn.Close(websocket.StatusNormalClosure, "")
		if message["type"] != "frontend_version" || message["version"] != "test-build" {
			encoded, _ := json.Marshal(message)
			t.Fatalf("配信する画面のIDと不一致です: %s", encoded)
		}
	}
}

func TestWebUIServesChromeExtensionRelease(t *testing.T) {
	dir := frontendFixture(t)
	if err := os.MkdirAll(filepath.Join(dir, "chrome-extension"), 0700); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{"speaker.crx": "fixture-crx", "updates.xml": "<gupdate/>", "version.json": "{}"} {
		if err := os.WriteFile(filepath.Join(dir, "chrome-extension", file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	if _, err := registerWebUI(mux, dir); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"speaker.crx", "updates.xml", "version.json", "missing.crx"} {
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/chrome-extension/"+file, nil))
		if file == "missing.crx" {
			if response.Code != http.StatusNotFound {
				t.Fatal(response.Code)
			}
			continue
		}
		if response.Code != http.StatusOK {
			t.Fatal(response.Code)
		}
		if file == "speaker.crx" {
			if response.Header().Get("Content-Type") != "application/x-chrome-extension" {
				t.Fatal(response.Header())
			}
		}
		if file != "speaker.crx" && response.Header().Get("Cache-Control") != "no-cache" {
			t.Fatal(response.Header())
		}
	}
}
