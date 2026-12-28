package registry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/plugins/browser"
	"github.com/tetetratra/smart-speaker/internal/tools"
)

type taggedTool struct {
	definedTool
	tags []string
}

func (t taggedTool) Definition() map[string]any {
	def := t.definedTool.Definition()
	def["tags"] = t.tags
	return def
}

func TestBuiltinTagsThroughActionListAndDetails(t *testing.T) {
	store, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	runtime := &actions.Runtime{Store: store}
	var extra []tools.Handler
	reg := New(Config{Actions: runtime, Displays: display.NewStore(), PluginTools: func() []tools.Handler {
		return append(browser.New().Tools(), extra...)
	}})
	runtime.Builtins = reg.Builtins
	store.Builtins = reg.BuiltinNames
	custom, err := store.Save("", actions.Spec{Name: "custom_fixture", Description: "確認", Tags: []string{"ホワイトボード"}, Parameters: json.RawMessage(`{"type":"object"}`), Script: "return {};"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	actions.RegisterHTTP(mux, runtime)
	list := func() map[string]actions.Action {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/actions", nil))
		var response struct{ Actions []actions.Action }
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &response) != nil {
			t.Fatalf("GET /api/actions: %d %s", rec.Code, rec.Body.String())
		}
		result := map[string]actions.Action{}
		for _, a := range response.Actions {
			result[a.Name] = a
		}
		return result
	}
	check := func(name string, want []string) {
		t.Helper()
		got := list()[name]
		if got.ID == "" || !reflect.DeepEqual(got.Tags, want) {
			t.Fatalf("%s tags=%v, want %v", name, got.Tags, want)
		}
	}
	check("set_whiteboard", []string{"ホワイトボード"})
	check("set_widget", []string{"ウィジェット"})
	check("list_actions", []string{"システム", "アクション"})
	check("browser_snapshot", []string{"ブラウザ"})
	check("capture_camera", []string{"カメラ"})
	check("list_camera_devices", []string{"カメラ"})
	check("select_camera_device", []string{"カメラ"})
	check("list_screen_capture_devices", []string{"ブラウザ"})
	check("select_screen_capture_device", []string{"ブラウザ"})
	check(custom.Name, []string{"ホワイトボード"})

	// 動的に登録されたプラグインのタグも、次回の一覧取得時に反映される。
	pluginTags := []string{" 情報 ", "情報", "", "会話"}
	extra = []tools.Handler{
		taggedTool{definedTool{"tagged_plugin"}, pluginTags},
		definedTool{"untagged_plugin"},
	}
	check("tagged_plugin", []string{"情報", "会話"})
	check("untagged_plugin", []string{})
	for _, a := range reg.Builtins() {
		if a.Name == "tagged_plugin" {
			a.Tags[0] = "書き換え"
		}
	}
	check("tagged_plugin", []string{"情報", "会話"})

	shown, err := reg.Handlers()["show_action"].Run(context.Background(), map[string]any{"name": "tagged_plugin"})
	if err != nil {
		t.Fatal(err)
	}
	a, ok := shown["action"].(actions.Action)
	if !ok || !reflect.DeepEqual(a.Tags, []string{"情報", "会話"}) {
		t.Fatalf("show_action=%#v", shown)
	}

	// 管理用のタグはモデルへ送るfunction定義に混入させない。
	for _, raw := range reg.Definitions() {
		def := raw.(map[string]any)
		if _, ok := def["tags"]; ok {
			t.Fatalf("頭脳AIのツール定義にタグが混入: %s", def["name"])
		}
	}
	if _, ok := reg.AIHandlers()["tagged_plugin"]; !ok {
		t.Fatal("タグによってツールの実行可否が変化した")
	}
}
