package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/tts"
	"github.com/tetetratra/smart-speaker/internal/localverify"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/plugins/playbackvolume"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"nhooyr.io/websocket"
)

// #511: 設定画面とAIツールの両方で変更した音量・TTSが、別の
// ストアとHTTPサーバーで起動し直した後にも共有され、実際の音声合成に使われる。
func TestAudioSettingsSurviveRepeatedServerRestarts(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	dir := t.TempDir()
	_, fake := localverify.New(ctx)
	calls := make(chan string, 4)
	adapter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.URL.Path
		r.URL.Path = "/tts"
		fake.ServeHTTP(w, r)
	}))
	defer adapter.Close()
	cfg := app.Config{WebDistDir: dir, TTS: tts.Config{
		StorePath: filepath.Join(dir, "tts.json"),
		Providers: []tts.ProviderConfig{{ID: "first", URL: adapter.URL + "/first"}, {ID: "second", URL: adapter.URL + "/second"}},
	}}
	for _, fixture := range []struct {
		level, provider string
		change          string
	}{
		{"low", "first", "screen"},
		{"boost", "second", "tool"},
		{"quiet", "first", ""},
	} {
		t.Run(fixture.change+"-"+fixture.level, func(t *testing.T) {
			selector, err := tts.NewSelector(cfg.TTS)
			if err != nil {
				t.Fatal(err)
			}
			volume, err := playbackvolume.New(plugin.Deps{DataDir: dir})
			if err != nil {
				t.Fatal(err)
			}
			services := runtimeServices{TTS: selector, Plugins: []plugin.Plugin{volume}}
			srv, chat, err := buildHTTPServer(cfg, nil, services)
			if err != nil {
				t.Fatal(err)
			}
			httpSrv := httptest.NewServer(srv.Handler)
			defer httpSrv.Close()
			defer chat.Close()
			conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpSrv.URL, "http")+"/ws/chat", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.CloseNow()
			readVolume := func(want string) {
				t.Helper()
				for {
					_, raw, err := conn.Read(ctx)
					if err != nil {
						t.Fatal(err)
					}
					var msg struct{ Type, Level string }
					if err = json.Unmarshal(raw, &msg); err != nil {
						t.Fatal(err)
					}
					if msg.Type == "playback_volume" {
						if msg.Level != want {
							t.Fatalf("画面の音量=%s want=%s", msg.Level, want)
						}
						return
					}
				}
			}
			readVolume(fixture.level)
			readTTS := func(method, body, want string) {
				t.Helper()
				out := httptest.NewRecorder()
				srv.Handler.ServeHTTP(out, httptest.NewRequest(method, "/api/tts", strings.NewReader(body)))
				var got tts.Selection
				if out.Code != http.StatusOK || json.Unmarshal(out.Body.Bytes(), &got) != nil || got.Provider != want {
					t.Fatalf("画面のTTS: %d %s want=%s", out.Code, out.Body.String(), want)
				}
			}
			readTTS(http.MethodGet, "", fixture.provider)

			registry := buildToolRegistry(nil, services)
			executor := execution.NewDynamic(registry.AIHandlers)
			tool := func(name, args, key, want string) {
				t.Helper()
				result := executor.Execute(ctx, types.ToolRequest{Name: name, Arguments: json.RawMessage(args)})
				var got map[string]any
				if json.Unmarshal(result.Output, &got) != nil || got[key] != want || got["error"] != nil {
					t.Fatalf("AIツール %s = %s want=%s", name, result.Output, want)
				}
			}
			tool("get_playback_volume", "{}", "level", fixture.level)
			tool("get_tts", "{}", "provider", fixture.provider)

			// HTTPとツールが同じ状態を示すだけでなく、実際の音声生成が
			// 復元したTTSに送られることも確かめる。
			stage, err := tts.NewStage(selector)
			if err != nil {
				t.Fatal(err)
			}
			runCtx, stop := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() { defer close(done); stage.Run(runCtx) }()
			defer func() { stop(); <-done; _ = stage.Close() }()
			select {
			case stage.Upstream <- types.EventTimelineItem{TimelineItem: types.TimelineItem{Kind: types.TimelineKindSpeech, Text: "再起動後の音声"}}:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			select {
			case event := <-stage.Downstream:
				if _, ok := event.(types.EventPlayableSpeech); !ok {
					t.Fatalf("音声合成の結果=%T", event)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			select {
			case got := <-calls:
				if got != "/"+fixture.provider {
					t.Fatalf("実際の音声合成先=%s want=%s", got, fixture.provider)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}

			switch fixture.change {
			case "screen":
				if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"set_playback_volume","level":"boost"}`)); err != nil {
					t.Fatal(err)
				}
				readVolume("boost")
				readTTS(http.MethodPut, `{"provider":"second"}`, "second")
				tool("get_playback_volume", "{}", "level", "boost")
				tool("get_tts", "{}", "provider", "second")
			case "tool":
				tool("set_playback_volume", `{"level":"quiet"}`, "level", "quiet")
				tool("set_tts", `{"provider":"first"}`, "provider", "first")
				readVolume("quiet")
				readTTS(http.MethodGet, "", "first")
			}
			// 各回終了時にWS・HTTP・TTSステージを停止。次の回では同じ
			// データディレクトリだけを使い、インメモリ状態を共有しない。
		})
	}
}
