package actions_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/tools/registry"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type sceneFixture struct {
	scenes    []map[string]any
	listError bool
	executed  []string
	name      string
}

func (f *sceneFixture) Name() string     { return f.name }
func (f *sceneFixture) AICallable() bool { return false }
func (f *sceneFixture) Definition() map[string]any {
	params := map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}
	if f.name == "switchbot_execute_scene" {
		params["properties"] = map[string]any{"scene_name": map[string]any{"type": "string"}}
		params["required"] = []string{"scene_name"}
	}
	return map[string]any{"name": f.name, "description": "Fixture", "type": "function", "parameters": params}
}
func (f *sceneFixture) Run(_ context.Context, args map[string]any) (map[string]any, error) {
	if f.name == "switchbot_list_scenes" {
		if f.listError {
			return nil, errors.New("一覧取得エラー")
		}
		return map[string]any{"scenes": f.scenes}, nil
	}
	f.executed = append(f.executed, args["scene_name"].(string))
	return map[string]any{"completed": true}, nil
}

func TestSceneSyncUsesExistingActionAndScheduleAPI(t *testing.T) {
	body, err := os.ReadFile("../../../docs/examples/sync-switchbot-scenes.js")
	if err != nil {
		t.Fatal(err)
	}
	store, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var records []types.ConversationInput
	deliver := func(_ context.Context, input types.ConversationInput) error {
		records = append(records, input)
		return nil
	}
	runtime := &actions.Runtime{Store: store, Deliver: deliver}
	list := &sceneFixture{name: "switchbot_list_scenes", scenes: []map[string]any{{"id": "1-a", "name": "照明"}, {"id": "2-b", "name": "暖房"}}}
	execute := &sceneFixture{name: "switchbot_execute_scene"}
	reg := registry.New(registry.Config{Actions: runtime, Deliver: deliver, PluginTools: func() []tools.Handler { return []tools.Handler{list, execute} }})
	exec := execution.NewDynamic(reg.Handlers)
	runtime.Names, runtime.Builtins, runtime.Execute, runtime.Title = reg.Names, reg.Builtins, exec.Execute, exec.Title
	store.Builtins = reg.BuiltinNames
	runner := script.New(exec.Execute, deliver).WithTitle(exec.Title).WithActions(func(id string) (actions.Action, error) { return actions.ScheduledAction(runtime.List(), id) })
	scheduled, err := schedules.New(filepath.Join(t.TempDir(), "schedules.json"), func(ctx context.Context, d schedules.Delivery) error {
		return runner.Run(ctx, d.ID, d.ActionID, d.Event, d.Test)
	})
	if err != nil {
		t.Fatal(err)
	}
	scheduled.SetActions(runtime.List)
	mux := http.NewServeMux()
	actions.RegisterHTTP(mux, runtime)
	schedules.RegisterHTTP(mux, scheduled, nil)
	req := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest(method, path, strings.NewReader(body)))
		return r
	}
	syncSpec := actions.Spec{Name: "sync_switchbot_scenes", Description: "シーン同期", ShortDescription: "シーン同期", Tags: []string{"メンテナンス"}, Parameters: json.RawMessage(`{"type":"object","properties":{"event":{"type":"object"}},"required":["event"],"additionalProperties":false}`), Script: string(body)}
	raw, _ := json.Marshal(syncSpec)
	create := req("POST", "/api/actions", string(raw))
	if create.Code != 201 {
		t.Fatal(create.Code, create.Body.String())
	}
	syncID := store.List()[0].ID
	// 無関係な利用者のアクションには同じタグがあっても触れない。
	unrelated, err := store.Save("", actions.Spec{Name: "my_home", Description: "手作業", Tags: []string{"SwitchBotシーン"}, Parameters: json.RawMessage(`{"type":"object"}`), Script: "return {};"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := scheduled.Create(schedules.Spec{ActionID: syncID, Trigger: schedules.Trigger{Cron: "0 3 * * *", Timezone: "Asia/Tokyo"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	run := func() *httptest.ResponseRecorder { return req("POST", "/api/schedules/"+s.ID+"/test", `{}`) }
	if initial := run(); initial.Code != 200 {
		t.Fatal(initial.Code, initial.Body.String())
	}
	find := func(name string) actions.Action {
		for _, a := range store.List() {
			if a.Name == name {
				return a
			}
		}
		return actions.Action{}
	}
	first := find("switchbot_scene_1_a")
	second := find("switchbot_scene_2_b")
	if first.ID == "" || second.ID == "" || first.ShortDescription != "照明" || !first.AICallable || !reflect.DeepEqual(first.Tags, []string{"SwitchBotシーン"}) {
		t.Fatal(first, second)
	}
	// 頭脳AIにはシーンごとのアクションだけが直接公開される。
	if _, present := reg.AIHandlers()[first.Name]; !present {
		t.Fatal("生成したシーンがAIに公開されません")
	}
	for _, name := range []string{"switchbot_list_scenes", "switchbot_execute_scene"} {
		if _, ok := reg.AIHandlers()[name]; ok {
			t.Fatal("下位ツールがAIに公開されています", name)
		}
		if _, ok := reg.Handlers()[name]; !ok {
			t.Fatal("下位ツールを通常の経路で実行できません", name)
		}
	}
	called := false
	for _, raw := range reg.Definitions() {
		name := raw.(map[string]any)["name"]
		if name == first.Name {
			called = true
		}
		if name == "switchbot_list_scenes" || name == "switchbot_execute_scene" {
			t.Fatal("下位定義がAIに公開されています", name)
		}
	}
	if !called {
		t.Fatal("生成済みシーンの定義がAIに渡っていません")
	}
	if got := run(); got.Code != 200 || find(first.Name).ID != first.ID || len(store.List()) != 4 {
		t.Fatal(got.Code, got.Body.String(), store.List())
	}
	// 追加タグや公開設定はシーン名が変わっても保持する。
	first.Tags = append(first.Tags, "生活")
	first.AICallable = false
	if _, err := store.Save(first.ID, first.Spec); err != nil {
		t.Fatal(err)
	}
	list.scenes = []map[string]any{{"id": "1-a", "name": "照明（新）"}, {"id": "3-c", "name": "テレビ"}}
	if got := run(); got.Code != 200 {
		t.Fatal(got.Code, got.Body.String())
	}
	renamed := find(first.Name)
	if renamed.ID != first.ID || renamed.ShortDescription != "照明（新）" || renamed.AICallable || !reflect.DeepEqual(renamed.Tags, []string{"SwitchBotシーン", "生活"}) || find(second.Name).ID != "" || find("switchbot_scene_3_c").ID == "" || find(unrelated.Name).ID != unrelated.ID {
		t.Fatal(store.List())
	}
	if len(execute.executed) != 0 {
		t.Fatal("同期が実際のシーンを実行した", execute.executed)
	}
	third := find("switchbot_scene_3_c")
	if !third.AICallable {
		t.Fatal("新たに同期したシーンがAI非公開です", third)
	}
	aiResult := call(t, reg, third.Name, map[string]any{})
	if aiResult["completed"] != true || !reflect.DeepEqual(execute.executed, []string{"テレビ"}) {
		t.Fatal("頭脳AIからのシーン実行が失敗", aiResult)
	}
	execute.executed = nil

	// 生成後はリモコン専用経路なしで通常の手動実行ができる。
	if got := req("POST", "/api/actions/"+renamed.ID+"/execute", `{}`); got.Code != 200 {
		t.Fatal(got.Code, got.Body.String())
	}
	if !reflect.DeepEqual(execute.executed, []string{"照明（新）"}) {
		t.Fatal(execute.executed)
	}
	// 同期前に別のIDが古いシーン名を引き継いでも、間違ったシーンは実行しない。
	list.scenes = []map[string]any{{"id": "1-a", "name": "さらに改名"}, {"id": "3-c", "name": "照明（新）"}}
	if got := req("POST", "/api/actions/"+renamed.ID+"/execute", `{}`); got.Code != 500 {
		t.Fatal(got.Code, got.Body.String())
	}
	if len(execute.executed) != 1 {
		t.Fatal("別IDのシーンが実行された", execute.executed)
	}

	before := store.List()
	list.listError = true
	if got := run(); got.Code != 500 || !reflect.DeepEqual(before, store.List()) {
		t.Fatal("取得失敗で変更した", got.Code, got.Body.String())
	}
	list.listError = false
	list.scenes = []map[string]any{{"id": "4", "name": "同名"}, {"id": "5", "name": "同名"}}
	if got := run(); got.Code != 500 || !reflect.DeepEqual(before, store.List()) {
		t.Fatal("重複名で変更した", got.Code, got.Body.String())
	}
	list.scenes = []map[string]any{}
	if got := run(); got.Code != 200 || len(store.List()) != 2 || find(unrelated.Name).ID != unrelated.ID {
		t.Fatal("空の正規一覧", got.Code, got.Body.String(), store.List())
	}
	for _, rec := range records {
		if rec.ModelShouldRespond {
			t.Fatalf("AIへの応答依頼が発生: %s", rec.Source)
		}
	}
}
