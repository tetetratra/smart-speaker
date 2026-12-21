package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/wschat"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"nhooyr.io/websocket"
)

func TestNavigateScreenUsesChatWebSocketWithoutHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	gw := gateway.New()
	mux := http.NewServeMux()
	chat := wschat.NewStage(mux, nil, nil, "fixture", screenupdates.Config{})
	g := graph.New()
	wireGraph(g, appStages{gateway: gw.Stage(), chat: chat})
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { cancel(); <-done; _ = g.Close() }()
	server := httptest.NewServer(mux)
	defer server.Close()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	_, _, err = conn.Read(ctx) // frontend_version
	if err != nil {
		t.Fatal(err)
	}
	reg := buildToolRegistry(nil, runtimeServices{Gateway: gw, Deliver: gw.Deliver})
	out := execution.NewDynamic(reg.Handlers).Execute(ctx, types.ToolRequest{Name: "navigate_screen", Arguments: json.RawMessage(`{"screen":"settings"}`)})
	if types.OutputError(string(out.Output)) != "" {
		t.Fatal(string(out.Output))
	}
	_, raw, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Type, Screen string }
	if json.Unmarshal(raw, &got) != nil || got.Type != "screen_navigation" || got.Screen != "settings" {
		t.Fatal(string(raw))
	}
}
