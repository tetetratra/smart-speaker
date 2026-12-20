package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"golang.org/x/oauth2"
	"gopkg.in/yaml.v3"
)

func TestToolAllowHookBeforeRemoteCall(t *testing.T) {
	const input = `{"text":"fixture-argument"}`
	for _, tc := range []struct {
		name, script   string
		hasHook, allow bool
	}{
		{"未設定", "", false, true},
		{"許可", `return args.text === "fixture-argument";`, true, true},
		{"拒否", `return false;`, true, false},
		{"空の本体", "", true, false},
		{"不正な構文", `const fixture_source = ;`, true, false},
		{"例外", `throw new Error(args.text + "fixture_source");`, true, false},
		{"文字列", `return "true";`, true, false},
		{"オブジェクト", `return new Boolean(true);`, true, false},
		{"期限", `for (;;) {}`, true, false},
		{"引数変更", `args.text = "different"; return true;`, true, false},
		{"アクションの呼び出し不可", `return typeof fetch === "undefined" && typeof require === "undefined" && typeof process === "undefined" && typeof event === "undefined" && typeof remote__hidden === "undefined";`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := sdk.NewServer(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
			calls := make(chan echoInput, 1)
			sdk.AddTool(upstream, &sdk.Tool{Name: "echo"}, func(_ context.Context, _ *sdk.CallToolRequest, args echoInput) (*sdk.CallToolResult, any, error) {
				calls <- args
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: args.Text}}}, nil, nil
			})
			remote := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return upstream }, nil))
			t.Cleanup(func() { remote.CloseClientConnections(); remote.Close() })
			cfg := ServerConfig{URL: remote.URL, AllowedTools: []string{"echo"}}
			if tc.hasHook {
				cfg.ToolAllowHooks = map[string]string{"echo": tc.script}
			}
			h := toolByName(t, newPlugin(t, Config{Servers: map[string]ServerConfig{"remote": cfg}}), "remote__echo")
			result := execution.New(map[string]tools.Handler{h.Name(): h}).Execute(t.Context(), types.ToolRequest{Name: h.Name(), Arguments: json.RawMessage(input)})
			out := string(result.Output)
			if tc.allow {
				if msg := types.OutputError(out); msg != "" || !strings.Contains(out, "fixture-argument") {
					t.Fatal(out)
				}
				select {
				case got := <-calls:
					if got.Text != "fixture-argument" {
						t.Fatal(got)
					}
				default:
					t.Fatal("許可された引数がMCPサーバーに届きませんでした")
				}
			} else {
				if !strings.Contains(types.OutputError(out), "実行していません") || strings.Contains(out, "fixture-argument") || strings.Contains(out, "fixture_source") {
					t.Fatal(out)
				}
				if len(calls) != 0 {
					t.Fatal("拒否した呼び出しが到達しました")
				}
			}
		})
	}
}

func TestToolAllowHookNameMustBelongToAnExposedTool(t *testing.T) {
	ts := newTestHTTPServer(t, nil)
	for _, name := range []string{"missing", "remote__echo", "hidden", fileDownloadName} {
		t.Run(name, func(t *testing.T) {
			p := newPlugin(t, Config{Servers: map[string]ServerConfig{
				"remote": {URL: ts.URL, AllowedTools: []string{"echo"}, ToolAllowHooks: map[string]string{name: "return true;"}},
				"other":  {URL: ts.URL, AllowedTools: []string{"echo"}},
			}})
			if got := strings.Join(toolNames(p), ","); got != "other__echo" {
				t.Fatal(got)
			}
			for _, state := range p.statuses {
				if state.Name == "remote" && (state.State != stateError || !strings.Contains(state.Message, "tool_allow_hooks")) {
					t.Fatal(state)
				}
			}
		})
	}
}

func TestToolAllowHookYAMLKeepsNullBodyAsFailClosed(t *testing.T) {
	var cfg ServerConfig
	dec := yaml.NewDecoder(strings.NewReader("tool_allow_hooks:\n  empty:\n  literal: 'return args.text === \"${HOOK_TEST}\";'\n"))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	if v, ok := cfg.ToolAllowHooks["empty"]; !ok || v != "" {
		t.Fatal("空の本体が設定なしとして扱われました")
	}
	t.Setenv("HOOK_TEST", "unexpected")
	if cfg.expanded().ToolAllowHooks["literal"] != cfg.ToolAllowHooks["literal"] {
		t.Fatal("スクリプトが環境変数展開されました")
	}
}

func TestFileDownloadAllowHookRunsBeforeDownload(t *testing.T) {
	const name = "files"
	cfg := ServerConfig{ToolAllowHooks: map[string]string{fileDownloadName: `return args.file_id === "fixture-file";`},
		FileDownload: &FileDownloadConfig{MaxBytes: 100}}
	oauth := newOAuthManager("", nil, nil)
	oauth.add(name, "", OAuthConfig{})
	const fakeToken = "fixture-token"
	oauth.server(name).tokens = oauth2.StaticTokenSource(&oauth2.Token{AccessToken: fakeToken, Expiry: time.Now().Add(time.Hour)})
	calls := 0
	h := &fileDownloadTool{
		name: "files__fetch_file", server: newServer(t.Context(), name, cfg, oauth),
		dir: t.TempDir(), active: make(chan struct{}, 1),
		execute: func(_ context.Context, _ FileDownloadConfig, id, dest, token string) error {
			calls++
			if id != "fixture-file" || token != fakeToken {
				t.Fatal("期待した合成ファイルだけを取得できませんでした")
			}
			return os.WriteFile(dest, []byte("test file"), 0o600)
		},
	}
	executor := execution.New(map[string]tools.Handler{h.Name(): h})
	for _, id := range []string{"deny-file", "fixture-file"} {
		raw, _ := json.Marshal(map[string]string{"file_id": id})
		out := executor.Execute(t.Context(), types.ToolRequest{Name: h.Name(), Arguments: raw})
		if id == "deny-file" {
			if !strings.Contains(types.OutputError(string(out.Output)), "実行していません") || calls != 0 {
				t.Fatal(out, calls)
			}
		} else {
			if !strings.Contains(string(out.Output), "file_path") || calls != 1 {
				t.Fatal(out, calls)
			}
		}
	}
}

func TestToolAllowHookMissingAfterReloadDisablesCachedHandlers(t *testing.T) {
	upstream := sdk.NewServer(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
	var calls atomic.Int32
	add := func(name string) {
		sdk.AddTool(upstream, &sdk.Tool{Name: name}, func(_ context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, any, error) {
			calls.Add(1)
			return &sdk.CallToolResult{}, nil, nil
		})
	}
	add("checked")
	add("unchecked")
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return upstream }, nil))
	t.Cleanup(func() { ts.CloseClientConnections(); ts.Close() })
	p := newPlugin(t, Config{Servers: map[string]ServerConfig{
		"remote": {URL: ts.URL, ToolAllowHooks: map[string]string{"checked": "return true;"}},
	}})
	oldHandler := toolByName(t, p, "remote__unchecked")
	upstream.RemoveTools("checked")
	p.reloadTools("remote")
	if len(p.Tools()) != 0 {
		t.Fatal("再読み込み後もツールを公開しています")
	}
	if _, err := oldHandler.Run(t.Context(), map[string]any{}); err == nil || !strings.Contains(err.Error(), "対象が見つからない") || calls.Load() != 0 {
		t.Fatal("再読み込み前のハンドラーからも実行できないはずです", err, calls.Load())
	}
	add("checked")
	p.reloadTools("remote")
	if len(p.Tools()) != 2 {
		t.Fatal("対象が戻ってもツールが再び公開されません")
	}
	if _, err := toolByName(t, p, "remote__unchecked").Run(t.Context(), map[string]any{}); err != nil || calls.Load() != 1 {
		t.Fatal("設定が有効なサーバーでフックなしのツールを実行できません", err, calls.Load())
	}
}
