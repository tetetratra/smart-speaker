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
	"github.com/tetetratra/smart-speaker/internal/components/wschat"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/features/whiteboard"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"nhooyr.io/websocket"
)

func TestWhiteboardToolAndScheduleUseExistingChatConnection(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	board, err := whiteboard.NewStore(filepath.Join(t.TempDir(), "whiteboard.json"), whiteboard.WhiteboardTarget)
	if err != nil {
		t.Fatal(err)
	}
	actionRuntime := fixtureActionRuntime(t, func(context.Context, types.ConversationInput) error { return nil })
	registry := buildToolRegistry(nil, runtimeServices{Whiteboard: board, Actions: actionRuntime})
	execute := execution.NewDynamic(registry.Handlers)
	mux := http.NewServeMux()
	// WebRTC offer を送らない表示専用の接続が、会話中の端末を奪わないことも確認する。
	displays := display.NewStore()
	displays.Join("voice", "会話端末")
	activeID, revision := displays.ActiveSelection()
	stage := wschat.NewStage(mux, displays, nil, "fixture", screenupdates.Config{Settings: []screenupdates.Setting{board.ScreenSetting()}}, nil)
	stage.Run(ctx)
	defer stage.CloseFn()
	server := httptest.NewServer(mux)
	defer server.Close()
	connect := func() *websocket.Conn {
		t.Helper()
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.CloseNow() })
		return c
	}
	read := func(c *websocket.Conn) string {
		t.Helper()
		for {
			_, raw, err := c.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var e struct {
				Type   string
				Blocks json.RawMessage
			}
			if err := json.Unmarshal(raw, &e); err != nil {
				t.Fatal(err)
			}
			if e.Type == "whiteboard" {
				return string(e.Blocks)
			}
		}
	}
	first := connect()
	defer first.CloseNow()
	if got := read(first); got != "[]" {
		t.Fatal(got)
	}
	// 定期スケジュールと同じアクションの呼び出し口。
	runner := script.New(execute.Execute, func(context.Context, types.ConversationInput) error { return nil }).WithTitle(execute.Title).WithActions(func(id string) (actions.Action, error) { return actions.ScheduledAction(actionRuntime.List(), id) })
	action := scheduledFixture(t, actionRuntime, "board_fixture", "朝の予定", `set_whiteboard({content:"定期スケジュールの表示"});`)
	if err := runner.Run(ctx, "fixture", action.ID, json.RawMessage(`{"source":"schedule"}`), false); err != nil {
		t.Fatal(err)
	}
	if got := read(first); !strings.Contains(got, "定期スケジュールの表示") {
		t.Fatal(got)
	}
	result := execute.Execute(ctx, types.ToolRequest{Name: "set_whiteboard", Arguments: json.RawMessage(`{"blocks":[{"type":"markdown","text":"新しいボード"}]}`)})
	if types.OutputError(string(result.Output)) != "" {
		t.Fatal(string(result.Output))
	}
	want := `[{"type":"markdown","text":"新しいボード"}]`
	if got := read(first); got != want {
		t.Fatal(got)
	}
	second := connect()
	defer second.CloseNow()
	if got := read(second); got != want {
		t.Fatal(got)
	}
	// HTMLブロックも別の配信経路を作らず、接続中の画面と後から接続した画面に届く。
	result = execute.Execute(ctx, types.ToolRequest{Name: "set_whiteboard", Arguments: json.RawMessage(`{"blocks":[{"type":"html","html":"<h2>図の見出し</h2><svg viewBox=\"0 0 10 10\"></svg>"}]}`)})
	if types.OutputError(string(result.Output)) != "" {
		t.Fatal(string(result.Output))
	}
	html := "<h2>図の見出し</h2><svg viewBox=\"0 0 10 10\"></svg>"
	verifyHTML := func(c *websocket.Conn) {
		t.Helper()
		var blocks []struct {
			Type string
			HTML string
		}
		if err := json.Unmarshal([]byte(read(c)), &blocks); err != nil || len(blocks) != 1 || blocks[0].Type != "html" || blocks[0].HTML != html {
			t.Fatal("HTMLが既存WebSocket経由で復元されません", blocks, err)
		}
	}
	verifyHTML(first)
	verifyHTML(second)
	third := connect()
	defer third.CloseNow()
	verifyHTML(third)
	if id, rev := displays.ActiveSelection(); id != activeID || rev != revision || len(displays.Snapshot()) != 1 {
		t.Fatal("表示専用接続が会話端末を変更しました", displays.Snapshot())
	}
}

// 本番と同じ画面通知設定・ツール実行経路で、2つの枠が互いを上書きしないことを確認する。
func TestWidgetAndWhiteboardIndependentThroughHTTPServer(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	dir := t.TempDir()
	boardPath := filepath.Join(dir, "whiteboard.json")
	widgetPath := filepath.Join(dir, "widget.json")
	board, err := whiteboard.NewStore(boardPath, whiteboard.WhiteboardTarget)
	if err != nil {
		t.Fatal(err)
	}
	widget, err := whiteboard.NewStore(widgetPath, whiteboard.WidgetTarget)
	if err != nil {
		t.Fatal(err)
	}
	deliver := func(context.Context, types.ConversationInput) error { return nil }
	services := runtimeServices{Whiteboard: board, Widget: widget, Actions: fixtureActionRuntime(t, deliver), Displays: display.NewStore(), Deliver: deliver}
	reg := buildToolRegistry(nil, services)
	execute := execution.NewDynamic(reg.Handlers)
	serverConfig, stage, err := buildHTTPServer(app.Config{WebDistDir: frontendFixture(t)}, nil, services)
	if err != nil {
		t.Fatal(err)
	}
	stage.Run(ctx)
	defer stage.CloseFn()
	server := httptest.NewServer(serverConfig.Handler)
	defer server.Close()

	connect := func() *websocket.Conn {
		t.Helper()
		c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.CloseNow() })
		return c
	}
	waitBoards := func(c *websocket.Conn, expected map[string]string) {
		t.Helper()
		seen := map[string]bool{}
		for len(seen) < len(expected) {
			_, raw, err := c.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var e struct {
				Type   string
				Blocks json.RawMessage
			}
			if err := json.Unmarshal(raw, &e); err != nil {
				t.Fatal(err)
			}
			want, ok := expected[e.Type]
			if ok {
				if string(e.Blocks) != want {
					t.Fatalf("%s: got %s want %s", e.Type, e.Blocks, want)
				}
				seen[e.Type] = true
			}
		}
	}
	call := func(name, args string) {
		t.Helper()
		result := execute.Execute(ctx, types.ToolRequest{Name: name, Arguments: json.RawMessage(args)})
		if types.OutputError(string(result.Output)) != "" {
			t.Fatal(name, string(result.Output))
		}
	}
	first := connect()
	second := connect()
	defer first.CloseNow()
	defer second.CloseNow()
	for _, c := range []*websocket.Conn{first, second} {
		waitBoards(c, map[string]string{"whiteboard": "[]", "widget": "[]"})
	}
	const morning = `[{"type":"markdown","text":"朝の予定"}]`
	const consultation = `[{"type":"markdown","text":"相談結果"}]`
	runner := script.New(execute.Execute, deliver).WithTitle(execute.Title).WithActions(func(id string) (actions.Action, error) {
		return actions.ScheduledAction(services.Actions.List(), id)
	})
	action := scheduledFixture(t, services.Actions, "widget_fixture", "朝の予定", `set_widget({blocks:[{type:"markdown", text:"朝の予定"}]});`)
	if err := runner.Run(ctx, "fixture", action.ID, json.RawMessage(`{"source":"schedule"}`), false); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*websocket.Conn{first, second} {
		waitBoards(c, map[string]string{"widget": morning})
	}
	call("set_whiteboard", `{"blocks":`+consultation+`}`)
	for _, c := range []*websocket.Conn{first, second} {
		waitBoards(c, map[string]string{"whiteboard": consultation})
	}

	// 新規接続でも両方の最終値を受け取る。
	reconnected := connect()
	defer reconnected.CloseNow()
	waitBoards(reconnected, map[string]string{"whiteboard": consultation, "widget": morning})
	call("set_whiteboard", `{"blocks":[]}`)
	waitBoards(reconnected, map[string]string{"whiteboard": "[]"})
	reconnected.CloseNow()
	reconnected = connect()
	defer reconnected.CloseNow()
	waitBoards(reconnected, map[string]string{"whiteboard": "[]", "widget": morning})
	call("set_whiteboard", `{"blocks":`+consultation+`}`)
	waitBoards(reconnected, map[string]string{"whiteboard": consultation})
	call("set_widget", `{"blocks":[]}`)
	waitBoards(reconnected, map[string]string{"widget": "[]"})
	last := connect()
	defer last.CloseNow()
	waitBoards(last, map[string]string{"whiteboard": consultation, "widget": "[]"})

	// 同じStoreを開き直しても、両方は別ファイルに保存されている。
	for _, tc := range []struct {
		path   string
		target whiteboard.Target
		want   string
	}{{boardPath, whiteboard.WhiteboardTarget, consultation}, {widgetPath, whiteboard.WidgetTarget, "[]"}} {
		store, err := whiteboard.NewStore(tc.path, tc.target)
		if err != nil {
			t.Fatal(err)
		}
		if got := string(store.ScreenSetting().Snapshot()["blocks"].(json.RawMessage)); got != tc.want {
			t.Fatal(got)
		}
	}
}
