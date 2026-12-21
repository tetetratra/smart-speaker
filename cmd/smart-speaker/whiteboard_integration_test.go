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
	board, err := whiteboard.NewStore(filepath.Join(t.TempDir(), "whiteboard.json"))
	if err != nil {
		t.Fatal(err)
	}
	registry := buildToolRegistry(nil, runtimeServices{Whiteboard: board})
	execute := execution.NewDynamic(registry.Handlers)
	mux := http.NewServeMux()
	stage := wschat.NewStage(mux, nil, nil, "fixture", screenupdates.Config{Settings: []screenupdates.Setting{board.ScreenSetting()}})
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
	// 既存の定期スケジュールと同じ JavaScript の呼び出し口。
	runner := script.New(execute.Execute, func(context.Context, types.ConversationInput) error { return nil }).WithTitle(execute.Title).WithNames(registry.Names)
	if err := runner.Run(ctx, "fixture", "朝の予定", `set_whiteboard({content:"定期スケジュールの表示"});`); err != nil {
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
}
