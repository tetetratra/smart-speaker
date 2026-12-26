package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/tools/registry"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// stdioEnv がある場合、テストのバイナリは stdio の MCP サーバーとして動く。stdio のサーバーのテストで子プロセスとして起動する。
const stdioEnv = "MCP_PLUGIN_TEST_STDIO_SERVER"

func TestMain(m *testing.M) {
	if os.Getenv(stdioEnv) != "" {
		if err := newTestMCPServer().Run(context.Background(), &sdk.StdioTransport{}); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type echoInput struct {
	Text string `json:"text" jsonschema:"返す文字列"`
}

// newTestMCPServer は、echo・fail・hidden のツールを持つ MCP サーバーを作る。
func newTestMCPServer() *sdk.Server {
	server := sdk.NewServer(&sdk.Implementation{Name: "test", Version: "1.0.0"}, nil)
	sdk.AddTool(server, &sdk.Tool{Name: "echo", Description: "文字列をそのまま返す"}, func(_ context.Context, _ *sdk.CallToolRequest, in echoInput) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "echo: " + in.Text + " " + os.Getenv("MCP_TEST_SUFFIX")}}}, nil, nil
	})
	sdk.AddTool(server, &sdk.Tool{Name: "fail", Description: "必ず失敗する"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: "壊れています"}}}, nil, nil
	})
	sdk.AddTool(server, &sdk.Tool{Name: "slow", Description: "3秒間返さない"}, func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, any, error) {
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
		return &sdk.CallToolResult{}, nil, nil
	})
	sdk.AddTool(server, &sdk.Tool{Name: "dup.name", Description: "置き換えると dup_name とぶつかる"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{}, nil, nil
	})
	sdk.AddTool(server, &sdk.Tool{Name: "dup_name", Description: "dup.name とぶつかる"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{}, nil, nil
	})
	sdk.AddTool(server, &sdk.Tool{Name: "hidden", Description: "allowed_tools で隠す"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{}, nil, nil
	})
	return server
}

func newTestHTTPServer(t *testing.T, check func(*http.Request) bool) *httptest.Server {
	t.Helper()
	server := newTestMCPServer()
	handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if check != nil && !check(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	// 待ち受け中の SSE の接続が残ると Close が待ち続けるので、先に切る。
	t.Cleanup(func() { ts.CloseClientConnections(); ts.Close() })
	return ts
}

func newPlugin(t *testing.T, cfg Config) *Plugin {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	p, err := New(plugin.Deps{AppContext: ctx, DataDir: t.TempDir(), Config: func(_ string, v any) error {
		*(v.(*Config)) = cfg
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func toolByName(t *testing.T, p *Plugin, name string) tools.Handler {
	t.Helper()
	for _, h := range p.Tools() {
		if h.Name() == name {
			return h
		}
	}
	t.Fatalf("ツール %s がありません", name)
	return nil
}

func toolNames(p *Plugin) []string {
	var names []string
	for _, h := range p.Tools() {
		names = append(names, h.Name())
	}
	return names
}

func TestRemoteServerTools(t *testing.T) {
	ts := newTestHTTPServer(t, func(r *http.Request) bool { return r.Header.Get("X-Token") == "secret-value" })
	t.Setenv("TEST_MCP_TOKEN", "secret-value")
	p := newPlugin(t, Config{Servers: map[string]ServerConfig{
		"remote": {URL: ts.URL, Headers: map[string]string{"X-Token": "${TEST_MCP_TOKEN}"}, AllowedTools: []string{"echo", "fail"}},
	}})

	if got := strings.Join(toolNames(p), ","); got != "remote__echo,remote__fail" {
		t.Fatalf("tools = %s", got)
	}
	echo := toolByName(t, p, "remote__echo")
	def := echo.(tools.DefinitionProvider).Definition()
	reg := registry.New(registry.Config{PluginTools: p.Tools})
	for _, action := range reg.Builtins() {
		if strings.HasPrefix(action.Name, "remote__") && strings.Join(action.Tags, ",") != "MCP,remote" {
			t.Fatalf("MCPタグ: %s %v", action.Name, action.Tags)
		}
	}
	params := def["parameters"].(map[string]any)
	if params["type"] != "object" || params["properties"].(map[string]any)["text"] == nil {
		t.Fatalf("parameters = %#v", params)
	}
	out, err := echo.Run(context.Background(), map[string]any{"text": "やあ"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out["result"].(string), "echo: やあ") {
		t.Fatalf("result = %#v", out)
	}

	_, err = toolByName(t, p, "remote__fail").Run(context.Background(), map[string]any{})
	if err == nil || !strings.Contains(err.Error(), "壊れています") {
		t.Fatalf("err = %v", err)
	}
	if p.Instructions() == "" {
		t.Fatal("ツールがあるのに指示文が空です")
	}
}

func TestStdioServerTools(t *testing.T) {
	p := newPlugin(t, Config{Servers: map[string]ServerConfig{
		"local": {Command: os.Args[0], Env: map[string]string{stdioEnv: "1", "MCP_TEST_SUFFIX": "stdio"}, AllowedTools: []string{"echo"}},
	}})
	out, err := toolByName(t, p, "local__echo").Run(context.Background(), map[string]any{"text": "a"})
	if err != nil {
		t.Fatal(err)
	}
	if out["result"] != "echo: a stdio" {
		t.Fatalf("result = %#v", out)
	}
}

func TestDisabledAndUnreachableServers(t *testing.T) {
	disabled := false
	p := newPlugin(t, Config{Servers: map[string]ServerConfig{
		"off":  {URL: "http://127.0.0.1:1/mcp", Enabled: &disabled},
		"down": {URL: "http://127.0.0.1:1/mcp"},
	}})
	if len(p.Tools()) != 0 || p.Instructions() != "" {
		t.Fatalf("tools = %v", toolNames(p))
	}
	mux := http.NewServeMux()
	p.RegisterHTTP(mux)
	got := serverStates(t, mux)
	if got["off"].State != stateDisabled || got["down"].State != stateError || got["down"].Message == "" {
		t.Fatalf("状態 = %+v", got)
	}
}

func TestConfigValidation(t *testing.T) {
	cases := map[string]ServerConfig{
		"bad name!": {URL: "http://example.test"},
		"none":      {},
		"both":      {URL: "http://example.test", Command: "x"},
		"stdioAuth": {Command: "x", OAuth: &OAuthConfig{}},
		"httpArgs":  {URL: "http://example.test", Args: []string{"a"}},
	}
	for serverName, sc := range cases {
		_, err := New(plugin.Deps{DataDir: t.TempDir(), Config: func(_ string, v any) error {
			*(v.(*Config)) = Config{Servers: map[string]ServerConfig{serverName: sc}}
			return nil
		}})
		if err == nil {
			t.Errorf("%s: エラーになりません", serverName)
		}
	}
}

func TestToolParameters(t *testing.T) {
	params, err := toolParameters(json.RawMessage(`{"$schema":"x","type":"object"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := params["$schema"]; ok {
		t.Fatalf("$schema が残っています: %#v", params)
	}
	if params["properties"] == nil {
		t.Fatalf("properties がありません: %#v", params)
	}
}

// GitHub の Issue 更新のように、不要な引数を省略するツール定義を頭脳AIまで保つ。
func TestOptionalArgumentsDefinition(t *testing.T) {
	h, err := newTool(&server{name: "github"}, &sdk.Tool{
		Name: "issue_write",
		InputSchema: json.RawMessage(`{
			"type":"object",
			"properties":{
				"method":{"type":"string","enum":["create","update"]},
				"parent_issue_number":{"type":"number","minimum":1}
			},
			"required":["method"]
		}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	reg := registry.New(registry.Config{PluginTools: func() []tools.Handler { return []tools.Handler{h} }})
	// API に送る JSON でも false が省略されず、任意引数が必須にならないことを確認する。
	data, err := json.Marshal(reg.Definitions())
	if err != nil {
		t.Fatal(err)
	}
	var defs []map[string]any
	if err := json.Unmarshal(data, &defs); err != nil {
		t.Fatal(err)
	}
	for _, def := range defs {
		if def["name"] != "github__issue_write" {
			continue
		}
		if strict, ok := def["strict"].(bool); !ok || strict {
			t.Fatalf("strict: false が保持されていません: %#v", def)
		}
		params := def["parameters"].(map[string]any)
		required := params["required"].([]any)
		if len(required) != 1 || required[0] != "method" {
			t.Fatalf("任意引数が必須になっています: %#v", params)
		}
		parent := params["properties"].(map[string]any)["parent_issue_number"].(map[string]any)
		if parent["type"] != "number" || parent["minimum"] != float64(1) {
			t.Fatalf("任意引数の制約が変わっています: %#v", parent)
		}
		return
	}
	t.Fatal("MCP ツールの定義がありません")
}

func TestResultTextTruncates(t *testing.T) {
	long := strings.Repeat("あ", maxResultLength+10)
	text := resultText(&sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: long}}})
	if !strings.HasSuffix(text, "（長いため、ここで切り詰めました）") {
		t.Fatalf("切り詰められていません")
	}
	structured := resultText(&sdk.CallToolResult{StructuredContent: map[string]any{"a": 1}})
	if structured != `{"a":1}` {
		t.Fatalf("structured = %s", structured)
	}
}

func TestCallTimeout(t *testing.T) {
	old := callTimeout
	callTimeout = 200 * time.Millisecond
	t.Cleanup(func() { callTimeout = old })
	ts := newTestHTTPServer(t, nil)
	p := newPlugin(t, Config{Servers: map[string]ServerConfig{"remote": {URL: ts.URL, AllowedTools: []string{"slow"}}}})
	started := time.Now()
	if _, err := toolByName(t, p, "remote__slow").Run(context.Background(), map[string]any{}); err == nil {
		t.Fatal("応答しないツールなのにエラーになりません")
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("打ち切るまでに %s かかりました", elapsed)
	}
}

func TestDuplicateToolNamesReachSharedConflictCheck(t *testing.T) {
	ts := newTestHTTPServer(t, nil)
	p := newPlugin(t, Config{Servers: map[string]ServerConfig{"remote": {URL: ts.URL, AllowedTools: []string{"dup.name", "dup_name"}}}})
	if got := strings.Join(toolNames(p), ","); got != "remote__dup_name,remote__dup_name" {
		t.Fatalf("tools = %s", got)
	}
}

func TestJavaScriptNamesKeepOriginalMCPName(t *testing.T) {
	for _, tc := range []struct{ server, remote, want string }{
		{"my-server", "read-item_name", "my_server__read_item_name"},
		{"123", "read_item", "_123__read_item"},
	} {
		h, err := newTool(&server{name: tc.server}, &sdk.Tool{Name: tc.remote, InputSchema: map[string]any{"type": "object"}})
		if err != nil {
			t.Fatal(err)
		}
		if h.Name() != tc.want || h.remoteName != tc.remote {
			t.Fatal(h.Name(), h.remoteName)
		}
	}
}

func TestCollidingMCPNamesCannotExecuteEitherTool(t *testing.T) {
	remoteCalled := make(chan string, 2)
	remote := sdk.NewServer(&sdk.Implementation{Name: "collision", Version: "1"}, nil)
	for _, name := range []string{"read-item", "read_item"} {
		sdk.AddTool(remote, &sdk.Tool{Name: name}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
			remoteCalled <- name
			return &sdk.CallToolResult{}, nil, nil
		})
	}
	server := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return remote }, nil))
	t.Cleanup(func() { server.CloseClientConnections(); server.Close() })
	p := newPlugin(t, Config{Servers: map[string]ServerConfig{"remote": {URL: server.URL}}})
	reg := registry.New(registry.Config{PluginTools: p.Tools})
	result := execution.NewDynamic(reg.Handlers).Execute(context.Background(), types.ToolRequest{Name: "remote__read_item", Arguments: json.RawMessage(`{}`)})
	if !strings.Contains(string(result.Output), "重複") {
		t.Fatal(string(result.Output))
	}
	select {
	case name := <-remoteCalled:
		t.Fatal("重複名で外部ツールを実行しました", name)
	default:
	}
	for _, def := range reg.Definitions() {
		if def.(map[string]any)["name"] == "remote__read_item" {
			t.Fatal("重複名がAIに公開されています")
		}
	}
	count := 0
	for _, action := range reg.Builtins() {
		if action.Name == "remote__read_item" {
			count++
			if action.AICallable {
				t.Fatal(action)
			}
		}
	}
	if count != 1 {
		t.Fatal("一覧のIDが重複しています", count)
	}

	// 一方だけを有効にした場合は、公開名ではなく元のMCP名で呼ぶ。
	single := newPlugin(t, Config{Servers: map[string]ServerConfig{"remote": {URL: server.URL, AllowedTools: []string{"read-item"}}}})
	singleRegistry := registry.New(registry.Config{PluginTools: single.Tools})
	singleResult := execution.NewDynamic(singleRegistry.Handlers).Execute(context.Background(), types.ToolRequest{Name: "remote__read_item", Arguments: json.RawMessage(`{}`)})
	if types.OutputError(string(singleResult.Output)) != "" {
		t.Fatal(string(singleResult.Output))
	}
	select {
	case name := <-remoteCalled:
		if name != "read-item" {
			t.Fatal(name)
		}
	default:
		t.Fatal("元のMCP名で呼べませんでした")
	}
}
