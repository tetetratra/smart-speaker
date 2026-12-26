package main

import (
	"encoding/json"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/plugins/browser"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// 旧画面切替の登録も実行もなくなり、同じレジストリの他の機能は残る。
func TestAppNavigationToolRemoved(t *testing.T) {
	gw := gateway.New()
	reg := buildToolRegistry(nil, runtimeServices{Gateway: gw, Deliver: gw.Deliver, Plugins: []plugin.Plugin{browser.New()}})

	var browserTools = map[string]bool{"browser_navigate": false, "browser_navigate_back": false}
	for _, def := range reg.Definitions() {
		name, _ := def.(map[string]any)["name"].(string)
		if _, ok := browserTools[name]; ok {
			browserTools[name] = true
		}
		if name == "navigate_screen" {
			t.Fatal("廃止した画面切替ツールが頭脳AIに公開されています")
		}
	}
	for name, found := range browserTools {
		if !found {
			t.Fatalf("Chrome拡張のツール %s が頭脳AIに公開されていません", name)
		}
	}
	for _, a := range reg.Builtins() {
		if a.Name == "navigate_screen" {
			t.Fatal("廃止した画面切替ツールがアクション一覧にあります")
		}
	}
	out := execution.NewDynamic(reg.Handlers).Execute(t.Context(), types.ToolRequest{Name: "navigate_screen", Arguments: json.RawMessage(`{"screen":"settings"}`)})
	if got := types.OutputError(string(out.Output)); got != "unknown function: navigate_screen" {
		t.Fatal(string(out.Output))
	}
}
