package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/schedule"
	"github.com/tetetratra/smart-speaker/internal/components/tts"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/participants"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/plugins/mcp"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"gopkg.in/yaml.v3"
)

func TestMCPAllowHooksThroughConversationAndSchedule(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	dir := t.TempDir()
	upstream := sdk.NewServer(&sdk.Implementation{Name: "probe", Version: "1"}, nil)
	type searchArgs struct {
		Collection string `json:"collection"`
	}
	calls := make(chan string, 8)
	sdk.AddTool(upstream, &sdk.Tool{Name: "lookup"}, func(_ context.Context, _ *sdk.CallToolRequest, args searchArgs) (*sdk.CallToolResult, any, error) {
		calls <- args.Collection
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "fixture-result"}}}, nil, nil
	})
	remote := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return upstream }, nil))
	defer func() { remote.CloseClientConnections(); remote.Close() }()
	cfgYAML := fmt.Sprintf("servers:\n  probe:\n    url: %q\n    allowed_tools: [lookup]\n    tool_allow_hooks:\n      lookup: |\n        return args.collection === \"manuals\";\n", remote.URL)
	p, err := mcp.New(plugin.Deps{AppContext: ctx, DataDir: dir, Config: func(_ string, target any) error {
		decoder := yaml.NewDecoder(strings.NewReader(cfgYAML))
		decoder.KnownFields(true)
		return decoder.Decode(target)
	}})
	if err != nil {
		t.Fatal(err)
	}
	brainChecked := make(chan bool, 2)
	ai := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Items []struct {
				Type   string `json:"type"`
				CallID string `json:"call_id"`
				Output string `json:"output"`
			} `json:"input"`
			Tools []struct{ Name string } `json:"tools"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		var allowed, blocked bool
		for _, item := range req.Items {
			if item.Type != "function_call_output" {
				continue
			}
			if item.CallID == "yes" {
				allowed = strings.Contains(item.Output, "fixture-result")
			}
			if item.CallID == "no" {
				blocked = strings.Contains(types.OutputError(item.Output), "実行していません")
			}
		}
		if n := len(req.Items); n > 0 && req.Items[n-1].Type == "function_call_output" {
			brainChecked <- allowed && blocked
			writeJSON(w, 200, map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": `{"recipient":null,"text":"","reference":"","no_reply":true,"follow_up_on_silence":false}`}}}}})
			return
		}
		for _, tool := range req.Tools {
			if tool.Name == "probe__lookup" {
				writeJSON(w, 200, map[string]any{"output": []any{
					map[string]any{"type": "function_call", "name": tool.Name, "call_id": "no", "arguments": `{"collection":"other"}`},
					map[string]any{"type": "function_call", "name": tool.Name, "call_id": "yes", "arguments": `{"collection":"manuals"}`},
				}})
				return
			}
		}
		http.Error(w, "missing advertised tool", 400)
	}))
	defer ai.Close()
	gw := gateway.New()
	history, err := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	memories, err := memory.NewStore(filepath.Join(dir, "memory.json"))
	if err != nil {
		t.Fatal(err)
	}
	actionStore, err := actions.New(filepath.Join(dir, "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	peers, err := participants.NewStore(filepath.Join(dir, "participants.json"))
	if err != nil {
		t.Fatal(err)
	}
	selector, err := tts.NewSelector(tts.Config{Providers: []tts.ProviderConfig{{ID: "fixture", URL: ai.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	services := runtimeServices{AppContext: ctx, Gateway: gw, Deliver: gw.Deliver, History: history, Participants: peers, Plugins: []plugin.Plugin{p}, TTS: selector,
		Actions: &actions.Runtime{Store: actionStore, Deliver: gw.Deliver}}
	services.Schedules, err = schedules.New(filepath.Join(dir, "schedules.json"), func(ctx context.Context, d schedules.Delivery) error {
		return services.Runner.Run(ctx, d.ID, d.ActionID, d.Event, true)
	})
	if err != nil {
		t.Fatal(err)
	}
	services.ScheduleStage = schedule.New(services.Schedules)
	services.Tools = buildToolRegistry(memories, services)
	executor := execution.NewDynamic(services.Tools.Handlers)
	services.Runner = script.New(executor.Execute, services.ScheduleStage.Deliver).WithActions(services.Schedules.ResolveAction)
	cfg := app.Config{APIKey: "fixture", RealtimeEndpoint: "ws" + strings.TrimPrefix(ai.URL, "http"), Brain: app.BrainConfig{Endpoint: ai.URL, Model: "fixture"}, Memory: app.MemoryConfig{Model: "fixture"}}
	server, chat, err := buildHTTPServer(cfg, memories, services)
	if err != nil {
		t.Fatal(err)
	}
	stages, err := buildStages(cfg, chat, memories, services)
	if err != nil {
		t.Fatal(err)
	}
	// キューへの投入完了と履歴ファイルの保存完了は別なので、片付けは記録係の終了を待つ。
	recorderDone := make(chan struct{})
	runRecorder := stages.recorder.Run
	stages.recorder.Run = func(ctx context.Context) {
		defer close(recorderDone)
		runRecorder(ctx)
	}
	g := graph.New()
	wireGraph(g, stages)
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { cancel(); <-done; <-recorderDone; g.Close() }()
	httpServer := httptest.NewServer(server.Handler)
	defer httpServer.Close()
	post := func(path, body string, status int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, httpServer.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpServer.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != status {
			t.Fatalf("%s: %d %s (%v)", path, resp.StatusCode, raw, err)
		}
		return raw
	}
	assertOneCall := func() {
		t.Helper()
		if len(calls) != 1 {
			t.Fatalf("MCP先で受けた呼び出しが1回ではありません: %d", len(calls))
		}
		if got := <-calls; got != "manuals" {
			t.Fatalf("引数が変わりました: %q", got)
		}
	}
	for _, tc := range []struct{ path, body string }{
		{"/api/conversation/user", `{"text":"新しい確認用資料を探す"}`},
		{"/api/conversation", `{"sender":"検証AI","text":"別の確認用資料を探す"}`},
	} {
		post(tc.path, tc.body, 202)
		select {
		case got := <-brainChecked:
			if !got {
				t.Fatal("頭脳AIに許可・拒否の結果が返っていません")
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		assertOneCall()
	}
	post("/api/actions", `{"name":"lookup_fixture","description":"検索を確認","parameters":{"type":"object","properties":{"collection":{"type":"string"}}},"script":"return probe__lookup(args);","ai_callable":false}`, 201)
	for i, tc := range []struct {
		script string
		status int
	}{
		{`probe__lookup({collection:"manuals"});`, 200},
		{`lookup_fixture({collection:"other"});`, 500},
	} {
		action := scheduledFixture(t, services.Actions, fmt.Sprintf("scheduled_fixture_%d", i), "検証用", tc.script)
		raw, _ := json.Marshal(map[string]any{"action_id": action.ID, "trigger": map[string]string{"cron": "0 8 * * *", "timezone": "Asia/Tokyo"}})
		var created struct{ Schedule schedules.Schedule }
		if err := json.Unmarshal(post("/api/schedules", string(raw), 201), &created); err != nil {
			t.Fatal(err)
		}
		result := post("/api/schedules/"+created.Schedule.ID+"/test", `{}`, tc.status)
		if tc.status == 200 {
			assertOneCall()
		} else if len(calls) != 0 || !strings.Contains(string(result), "実行していません") {
			t.Fatal("自作アクション経由の拒否が反映されませんでした", string(result))
		}
	}
}
