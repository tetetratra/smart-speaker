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
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/localverify"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/plugins/playbackvolume"
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"nhooyr.io/websocket"
)

// 画面とAIツールで変更した全端末共通の設定は、再起動後も同じファイルから復元される。
// 半覚醒は設定ではないため再起動で終わり、復元したTTSは実際の音声合成先に反映される。
func TestGlobalSettingsSurviveRepeatedServerRestarts(t *testing.T) {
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
		level, provider, theme string
		required               bool
		change                 string
	}{
		{"low", "first", "light", false, "screen"},
		{"boost", "second", "dark", true, "tool"},
		{"quiet", "first", "light", false, ""},
	} {
		t.Run(fixture.change+"-"+fixture.level, func(t *testing.T) {
			settings, err := globalsettings.NewStore(globalsettings.Paths{TTS: cfg.TTS.StorePath, Volume: filepath.Join(dir, "playback-volume.json"), WakeMode: filepath.Join(dir, "wake-mode.json"), Theme: filepath.Join(dir, "theme.json")})
			if err != nil {
				t.Fatal(err)
			}
			selector, err := tts.NewSelector(cfg.TTS, settings)
			if err != nil {
				t.Fatal(err)
			}
			wake, err := wakemode.NewStore(settings, wakemode.DefaultSettings())
			if err != nil {
				t.Fatal(err)
			}
			volume := playbackvolume.New(plugin.Deps{DataDir: dir}, settings)
			services := runtimeServices{TTS: selector, Settings: settings, WakeMode: wake, Plugins: []plugin.Plugin{volume}}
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
			readSetting := func(kind, field, want string) {
				t.Helper()
				for {
					_, raw, err := conn.Read(ctx)
					if err != nil {
						t.Fatal(err)
					}
					var msg map[string]any
					if err = json.Unmarshal(raw, &msg); err != nil {
						t.Fatal(err)
					}
					if msg["type"] == kind {
						if msg[field] != want {
							t.Fatalf("画面の%s=%v want=%s", kind, msg[field], want)
						}
						return
					}
				}
			}
			// 初回の複数購読通知に到着順の保証はないため、両方を取得するまで読む。
			initial := map[string]string{}
			for len(initial) < 2 {
				_, raw, err := conn.Read(ctx)
				if err != nil {
					t.Fatal(err)
				}
				var msg map[string]any
				if err := json.Unmarshal(raw, &msg); err != nil {
					t.Fatal(err)
				}
				switch msg["type"] {
				case "playback_volume":
					initial["volume"], _ = msg["level"].(string)
				case "theme":
					initial["theme"], _ = msg["mode"].(string)
				}
			}
			if initial["volume"] != fixture.level || initial["theme"] != fixture.theme {
				t.Fatal(initial, fixture)
			}
			readWake := func(method, path, body string, required, awake bool) {
				t.Helper()
				out := httptest.NewRecorder()
				srv.Handler.ServeHTTP(out, httptest.NewRequest(method, path, strings.NewReader(body)))
				var got wakemode.Snapshot
				if out.Code != http.StatusOK || json.Unmarshal(out.Body.Bytes(), &got) != nil || got.Required != required || got.Awake != awake {
					t.Fatalf("まどろみ設定: %d %s want=%v/%v", out.Code, out.Body.String(), required, awake)
				}
			}
			readWake(http.MethodGet, "/api/wake-mode", "", fixture.required, false)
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
				readSetting("playback_volume", "level", "boost")
				if err := conn.Write(ctx, websocket.MessageText, []byte(`{"type":"set_theme","mode":"dark"}`)); err != nil {
					t.Fatal(err)
				}
				readSetting("theme", "mode", "dark")
				readWake(http.MethodPut, "/api/wake-mode", `{"required":true}`, true, false)
				readWake(http.MethodPost, "/api/wake-mode/wake", "", true, true)
				readTTS(http.MethodPut, `{"provider":"second"}`, "second")
				tool("get_playback_volume", "{}", "level", "boost")
				tool("get_tts", "{}", "provider", "second")
			case "tool":
				tool("set_playback_volume", `{"level":"quiet"}`, "level", "quiet")
				tool("set_tts", `{"provider":"first"}`, "provider", "first")
				readSetting("playback_volume", "level", "quiet")
				tool("set_theme", `{"mode":"light"}`, "mode", "light")
				readSetting("theme", "mode", "light")
				result := executor.Execute(ctx, types.ToolRequest{Name: "set_wake_mode", Arguments: json.RawMessage(`{"required":false}`)})
				var got struct {
					Mode  wakemode.Snapshot
					Error any
				}
				if json.Unmarshal(result.Output, &got) != nil || got.Error != nil || got.Mode.Required || got.Mode.Awake {
					t.Fatal(string(result.Output))
				}
				readWake(http.MethodGet, "/api/wake-mode", "", false, false)
				readTTS(http.MethodGet, "", "first")
			}
			// 各回終了時にWS・HTTP・TTSステージを停止。次の回では同じ
			// データディレクトリだけを使い、インメモリ状態を共有しない。
		})
	}
}
