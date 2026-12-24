package registry

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type hiddenTool struct{ definedTool }

func (hiddenTool) AICallable() bool { return false }
func (t hiddenTool) Definition() map[string]any {
	return map[string]any{"type": "function", "name": t.name, "description": "非公開の内蔵ツール", "parameters": map[string]any{"type": "object", "properties": map[string]any{}}}
}
func (hiddenTool) Run(context.Context, map[string]any) (map[string]any, error) {
	return map[string]any{"ok": true}, nil
}

func TestPrivateBuiltinAvailableInManualAndScriptButNotAI(t *testing.T) {
	store, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	runtime := &actions.Runtime{Store: store, Deliver: func(context.Context, types.ConversationInput) error { return nil }}
	reg := New(Config{Actions: runtime, PluginTools: func() []tools.Handler {
		return []tools.Handler{hiddenTool{definedTool{"private_builtin"}}, hiddenTool{definedTool{"conflicted_builtin"}}, definedTool{"conflicted_builtin"}}
	}})
	runtime.Builtins, runtime.Names = reg.Builtins, reg.Names
	exec := execution.NewDynamic(reg.Handlers)
	runtime.Execute, runtime.Title = exec.Execute, exec.Title
	for _, a := range runtime.List() {
		if a.Name == "private_builtin" {
			if a.AICallable || a.NameConflict {
				t.Fatal(a)
			}
			if result, err := runtime.ExecuteManual(context.Background(), a.ID, map[string]any{}); err != nil || result["ok"] != true {
				t.Fatal(result, err)
			}
		}
		if a.Name == "conflicted_builtin" {
			if a.AICallable || !a.NameConflict {
				t.Fatal(a)
			}
			if _, err := runtime.ExecuteManual(context.Background(), a.ID, map[string]any{}); err == nil {
				t.Fatal("重複名が実行可能")
			}
		}
	}
	if _, ok := reg.AIHandlers()["private_builtin"]; ok {
		t.Fatal("AIに非公開の内蔵が直接実行可能")
	}
	for _, def := range reg.Definitions() {
		if def.(map[string]any)["name"] == "private_builtin" {
			t.Fatal("非公開内蔵の定義がAIに渡った")
		}
	}
	if _, err := store.Save("", actions.Spec{Name: "public_wrapper", Description: "公開用", Parameters: []byte(`{"type":"object"}`), Script: `return private_builtin({});`, AICallable: true}); err != nil {
		t.Fatal(err)
	}
	e := execution.NewDynamic(reg.AIHandlers)
	result := e.Execute(context.Background(), types.ToolRequest{Name: "public_wrapper", Arguments: []byte(`{}`)})
	if string(result.Output) != `{"ok":true}` {
		t.Fatal(string(result.Output))
	}
}
