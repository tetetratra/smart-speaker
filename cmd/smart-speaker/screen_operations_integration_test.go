package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/tts"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/plugins/playbackvolume"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
	"github.com/tetetratra/smart-speaker/internal/types"
	"nhooyr.io/websocket"
)

// 画面と同じ HTTP / WebSocket から操作し、本番のグラフ経由で履歴保存と画面配信を確かめる。
// マイクを接続していない間の操作では、記録だけで AI への接続や応答を始めてはいけない。
func TestScreenOperationsAreSavedAndBroadcastWithoutStartingAI(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dir := t.TempDir()
	var apiCalls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls.Add(1)
		http.Error(w, "操作の記録だけでAIを呼びました", 500)
	}))
	defer api.Close()
	history, err := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	memories, err := memory.NewStore(filepath.Join(dir, "memories.json"))
	if err != nil {
		t.Fatal(err)
	}
	settings, err := globalsettings.NewStore(globalsettings.Paths{WakeMode: filepath.Join(dir, "wake.json"), Theme: filepath.Join(dir, "theme.json"), Volume: filepath.Join(dir, "playback-volume.json"), TTS: filepath.Join(dir, "tts.json")})
	if err != nil {
		t.Fatal(err)
	}
	wake, err := wakemode.NewStore(settings, wakemode.Settings{ConversationTimeout: 3 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	var runs atomic.Int32
	jobs, err := schedules.New(filepath.Join(dir, "schedules.json"), func(context.Context, schedules.Delivery) error { runs.Add(1); return nil })
	if err != nil {
		t.Fatal(err)
	}
	gw := gateway.New()
	fixtureRuntime := fixtureActionRuntime(t, gw.Deliver)
	firstAction := scheduledFixture(t, fixtureRuntime, "first_fixture", "検証用スケジュール", `1 + 1;`)
	secondAction := scheduledFixture(t, fixtureRuntime, "second_fixture", "変更後のスケジュール", `1 + 1;`)
	jobs.SetActions(fixtureRuntime.List)
	volume := playbackvolume.New(plugin.Deps{Deliver: gw.Deliver}, settings)
	selector, err := tts.NewSelector(tts.Config{Providers: []tts.ProviderConfig{{ID: "local", URL: api.URL}}}, settings)
	if err != nil {
		t.Fatal(err)
	}
	services := runtimeServices{Gateway: gw, Deliver: gw.Deliver, History: history, WakeMode: wake, Settings: settings, Schedules: jobs, TTS: selector, Plugins: []plugin.Plugin{volume}}
	cfg := app.Config{APIKey: "local", RealtimeEndpoint: "ws" + strings.TrimPrefix(api.URL, "http"), Brain: app.BrainConfig{Endpoint: api.URL, Model: "local"}, Memory: app.MemoryConfig{Model: "local"}}
	server, chat, err := buildHTTPServer(cfg, memories, services)
	if err != nil {
		t.Fatal(err)
	}
	stages, err := buildStages(cfg, chat, memories, services)
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New()
	wireGraph(g, stages)
	ready := make(chan struct{})
	runChat := chat.Run
	chat.Run = func(ctx context.Context) { runChat(ctx); close(ready) }
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { cancel(); <-done; g.Close() }()
	<-ready
	httpServer := httptest.NewServer(server.Handler)
	defer httpServer.Close()
	dial := func(path string) *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		return conn
	}
	// 旧パスは WebSocket を受け付けない。ブラウザーと同じ公開ハンドラーで確かめる。
	for _, path := range []string{"/ws/theme", "/ws/wake-mode", "/ws/playback-volume"} {
		conn, response, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+path, nil)
		if err == nil {
			conn.CloseNow()
			t.Fatalf("廃止したパス %s で WebSocket に接続できました", path)
		}
		if response == nil || response.StatusCode == http.StatusSwitchingProtocols {
			t.Fatalf("%s の応答: %+v, %v", path, response, err)
		}
	}
	chatConn := dial("/ws/chat")
	expectRecord := func(title, text string) {
		t.Helper()
		for {
			_, raw, err := chatConn.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var message struct {
				Type    string `json:"type"`
				Records []struct {
					ID, Role, Source, Title, Text string
					UserAlreadyKnows              bool `json:"user_already_knows"`
				} `json:"records"`
			}
			if err := json.Unmarshal(raw, &message); err != nil {
				t.Fatal(err)
			}
			if message.Type != "conversation_records" {
				continue
			}
			if len(message.Records) != 1 {
				t.Fatal(string(raw))
			}
			record := message.Records[0]
			if record.Source != screenoperation.Source || record.Role != types.RoleSystem || record.Title != title || !strings.Contains(record.Text, text) || !record.UserAlreadyKnows {
				t.Fatal(string(raw))
			}
			records := history.Snapshot()
			if len(records) == 0 || records[len(records)-1].ID != record.ID || !records[len(records)-1].UserAlreadyKnows {
				t.Fatal("配信前に履歴が保存されていません", records)
			}
			return
		}
	}
	request := func(method, path, body string, want int) map[string]json.RawMessage {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, httpServer.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		response, err := httpServer.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("%s %s: %d", method, path, response.StatusCode)
		}
		var result map[string]json.RawMessage
		if want == 200 || want == 201 {
			if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	for _, test := range []struct{ payload, invalid, title, text string }{
		{`{"type":"set_playback_volume","level":"boost"}`, `{"type":"set_playback_volume","level":"invalid"}`, "音量変更", "boost"},
		{`{"type":"set_theme","mode":"dark"}`, `{"type":"set_theme","mode":"invalid"}`, "テーマ変更", "dark"},
		{`{"type":"set_wake_mode","required":true}`, `{"type":"set_wake_mode","required":null}`, "まどろみ変更", "有効"},
	} {
		conn := dial("/ws/chat")
		if err := conn.Write(ctx, websocket.MessageText, []byte(test.invalid)); err != nil {
			t.Fatal(err)
		}
		if err := conn.Write(ctx, websocket.MessageText, []byte(test.payload)); err != nil {
			t.Fatal(err)
		}
		expectRecord(test.title, test.text)
	}
	request("POST", "/api/navigation", `{"screen":"settings"}`, 404)
	result := request("POST", "/api/memories", `{"content":"検証用の新しいメモリ"}`, 201)
	var item struct{ ID string }
	if err := json.Unmarshal(result["memory"], &item); err != nil {
		t.Fatal(err)
	}
	expectRecord("メモリ追加", "検証用の新しいメモリ")
	request("PUT", "/api/memories/"+item.ID, `{"content":"編集後のメモリ"}`, 200)
	expectRecord("メモリ編集", "編集後のメモリ")
	request("DELETE", "/api/memories/"+item.ID, "", 204)
	expectRecord("メモリ削除", "編集後のメモリ")
	spec := `{"action_id":"` + firstAction.ID + `","trigger":{"cron":"0 8 * * *","timezone":"Asia/Tokyo"}}`
	result = request("POST", "/api/schedules", spec, 201)
	if err := json.Unmarshal(result["schedule"], &item); err != nil {
		t.Fatal(err)
	}
	expectRecord("スケジュール追加", firstAction.ID)
	request("PUT", "/api/schedules/"+item.ID, strings.Replace(spec, firstAction.ID, secondAction.ID, 1), 200)
	expectRecord("スケジュール編集", secondAction.ID)
	request("POST", "/api/schedules/"+item.ID+"/test", `{}`, 200)
	expectRecord("スケジュールのテスト", item.ID)
	request("DELETE", "/api/schedules/"+item.ID, "", 204)
	expectRecord("スケジュール削除", item.ID)
	// 不正な操作、読取、対象外の半覚醒は、成功した手操作として記録されない。
	before := len(history.Snapshot())
	request("POST", "/api/navigation", `{"screen":"invalid"}`, 404)
	request("POST", "/api/memories", `{"content":""}`, 400)
	request("PUT", "/api/schedules/missing", spec, 404)
	request("GET", "/api/memories", "", 200)
	request("POST", "/api/wake-mode/wake", "", 200)
	// 最後の正常操作が届いたことを待ち、それより前の失敗操作の記録が無いことを確かめる。
	request("POST", "/api/memories", `{"content":"確認の最後の保存"}`, 201)
	expectRecord("メモリ追加", "確認の最後の保存")
	if got := len(history.Snapshot()); got != before+1 {
		t.Fatalf("失敗・読取・半覚醒も記録しました: %d -> %d", before, got)
	}
	saved, err := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Snapshot()) != len(history.Snapshot()) {
		t.Fatal("履歴がファイルへ保存されていません")
	}
	if apiCalls.Load() != 0 || runs.Load() != 1 {
		t.Fatal(fmt.Sprintf("AI呼出=%d, テスト実行=%d", apiCalls.Load(), runs.Load()))
	}
}
