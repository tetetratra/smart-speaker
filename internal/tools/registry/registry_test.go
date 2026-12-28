package registry

import (
	"context"
	"encoding/json"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestRegistryRegistersCoreTools(t *testing.T) {
	reg := New(Config{})

	for _, name := range []string{"navigate_screen", "write_diary", "aircon_control", "light_control", "blind_control", "switchbot_control_device"} {
		if _, ok := reg.Handlers()[name]; ok {
			t.Fatalf("%s should not be registered", name)
		}
	}
	if _, ok := definitionByName(reg, "set_whiteboard"); !ok {
		t.Fatal("set_whiteboard should be registered")
	}
}

func TestRegistryRegistersPublishEventWithDelivery(t *testing.T) {
	if _, ok := New(Config{}).Handlers()["publish_event"]; ok {
		t.Fatal("送信先がないのにイベント発行ツールが登録されました")
	}
	reg := New(Config{Deliver: func(context.Context, types.ConversationInput) error { return nil }})
	assertRegistered(t, reg, "publish_event")
	if _, ok := reg.Handlers()["publish_event"]; !ok {
		t.Fatal("イベント発行ツールの実行器が登録されませんでした")
	}
}

func TestRegistryRegistersDisplayTools(t *testing.T) {
	devices := display.NewStore()
	reg := New(Config{Displays: devices})
	assertRegistered(t, reg, "list_display")
	assertRegistered(t, reg, "select_display")
	for _, name := range []string{"list_camera_devices", "select_camera_device", "list_screen_capture_devices", "select_screen_capture_device"} {
		assertRegistered(t, reg, name)
	}
	for _, name := range []string{"list_capture_devices", "select_capture_device"} {
		if _, ok := reg.Handlers()[name]; ok {
			t.Fatalf("old tool registered: %s", name)
		}
	}
	before, _ := json.Marshal(reg.Definitions())
	devices.Register("phone", "phone", "iPhone")
	devices.SetAvailable("phone", display.Camera, true)
	devices.SetAvailable("phone", display.Screen, true)
	after, _ := json.Marshal(reg.Definitions())
	if string(before) != string(after) {
		t.Fatal("端末の許可状態でツール定義が変わった")
	}
}

func TestRegistryDefinitionsIncludesSetWhiteboard(t *testing.T) {
	reg := New(Config{})

	found := false
	for _, def := range reg.Definitions() {
		if m, ok := def.(map[string]any); ok && m["name"] == "set_whiteboard" {
			found = true
		}
	}
	if !found {
		t.Fatal("Definitions should include set_whiteboard")
	}
	if _, ok := reg.Handlers()["set_whiteboard"]; !ok {
		t.Fatal("set_whiteboard handler should remain registered")
	}
}

func TestRegistryOmitsSetVolumeTool(t *testing.T) {
	reg := New(Config{})

	if _, ok := definitionByName(reg, "set_volume"); ok {
		t.Fatal("set_volume should not be registered")
	}
	if _, ok := reg.Handlers()["set_volume"]; ok {
		t.Fatal("set_volume handler should not be registered")
	}
}

func TestRegistryOmitsScheduleTimerTool(t *testing.T) {
	reg := New(Config{})

	if _, ok := definitionByName(reg, "schedule_timer"); ok {
		t.Fatal("schedule_timer should not be registered")
	}
	if _, ok := reg.Handlers()["schedule_timer"]; ok {
		t.Fatal("schedule_timer handler should not be registered")
	}
}

// メモリの保存先があるときだけ、メモリのツールを登録する。
func TestRegistryMemoryToolsOnlyWithStore(t *testing.T) {
	store, err := memory.NewStore(filepath.Join(t.TempDir(), "memories.json"))
	if err != nil {
		t.Fatal(err)
	}
	reg := New(Config{Memory: store})
	assertRegistered(t, reg, "list_memories")
	for _, name := range []string{"add_memory", "update_memory", "delete_memory"} {
		assertRegistered(t, reg, name)
	}
	if _, ok := New(Config{}).Handlers()["add_memory"]; ok {
		t.Fatal("保存先がないのにメモリのツールが登録されました")
	}
}

func assertRegistered(t *testing.T, reg *Registry, name string) {
	t.Helper()
	if _, ok := definitionByName(reg, name); !ok {
		t.Fatalf("%s should be registered", name)
	}
}

// definitionByName は登録済みの tool 定義（アプリ内のメタデータを含む）を名前で探す。
func definitionByName(r *Registry, name string) (map[string]any, bool) {
	for _, e := range r.all() {
		if e.def == nil {
			continue
		}
		if defName, ok := e.def["name"].(string); ok && defName == name {
			return e.def, true
		}
	}
	return nil, false
}

// プラグインのツールは、定義を持つものだけ登録する。
func TestRegistryPluginTools(t *testing.T) {
	reg := New(Config{PluginTools: func() []tools.Handler { return []tools.Handler{definedTool{name: "plugin_tool"}, undefinedTool{}} }})
	assertRegistered(t, reg, "plugin_tool")
	if _, ok := reg.Handlers()["undefined_tool"]; ok {
		t.Fatal("定義のないツールが登録されました")
	}
}

// あとから増えたプラグインのツールも、作り直さずに定義とハンドラに出る。
func TestRegistryPluginToolsAddedLater(t *testing.T) {
	var current []tools.Handler
	reg := New(Config{PluginTools: func() []tools.Handler { return current }})
	if _, ok := reg.Handlers()["later_tool"]; ok {
		t.Fatal("まだないツールが登録されています")
	}
	current = []tools.Handler{definedTool{name: "later_tool"}}
	assertRegistered(t, reg, "later_tool")
	if _, ok := reg.Handlers()["later_tool"]; !ok {
		t.Fatal("あとから増えたツールのハンドラがありません")
	}
}

type undefinedTool struct{}

func (undefinedTool) Name() string { return "undefined_tool" }
func (undefinedTool) Run(context.Context, map[string]any) (map[string]any, error) {
	return nil, nil
}

type definedTool struct{ name string }

func (t definedTool) Name() string { return t.name }
func (definedTool) Run(context.Context, map[string]any) (map[string]any, error) {
	return nil, nil
}
func (t definedTool) Definition() map[string]any {
	return map[string]any{"type": "function", "name": t.name}
}

func TestRegistryRegistersConversationQueryWithHistory(t *testing.T) {
	if _, ok := New(Config{}).Handlers()["query_conversation_history"]; ok {
		t.Fatal("履歴なしで検索ツールが登録されました")
	}
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := history.Append(types.ConversationInput{
		ID: "fixture", Source: "external_event", Title: "iphone_activity", Role: types.RoleSystem,
		CreatedAt: time.Now(), Record: types.ConversationRecord{Text: "fixture payload"},
	}); err != nil {
		t.Fatal(err)
	}
	reg := New(Config{History: history})
	assertRegistered(t, reg, "query_conversation_history")
	got := execution.New(reg.Handlers()).Execute(t.Context(), types.ToolRequest{
		Name: "query_conversation_history", Arguments: json.RawMessage(`{"where":{"source":"external_event","title":"iphone_activity"},"limit":1}`),
	})
	var result struct {
		Records []struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		} `json:"records"`
	}
	if err := json.Unmarshal(got.Output, &result); err != nil || len(result.Records) != 1 || result.Records[0].ID != "fixture" || result.Records[0].Text != "fixture payload" {
		t.Fatalf("result=%s err=%v", got.Output, err)
	}
}
