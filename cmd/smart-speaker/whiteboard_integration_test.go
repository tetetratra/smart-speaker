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
	stage := wschat.NewStage(mux, displays, nil, "fixture", screenupdates.Config{Settings: []screenupdates.Setting{board.ScreenSetting()}})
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
