package registry

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestRegistryInspectionToolsRequireIdentifiers(t *testing.T) {
	store, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	service, err := schedules.New(filepath.Join(t.TempDir(), "schedules.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	reg := New(Config{Actions: &actions.Runtime{Store: store}, Schedules: service})
	for _, name := range []string{"show_action", "show_schedule"} {
		t.Run(name, func(t *testing.T) {
			assertRegistered(t, reg, name)
			if _, ok := New(Config{}).Handlers()[name]; ok {
				t.Fatal("機能未設定でもツールが公開されています")
			}
			definition, ok := definitionByName(reg, name)
			if !ok || definition["strict"] != true {
				t.Fatal(definition)
			}
			raw, _ := json.Marshal(definition["parameters"])
			var schema jsonschema.Schema
			if err := json.Unmarshal(raw, &schema); err != nil {
				t.Fatal(err)
			}
			resolved, err := schema.Resolve(nil)
			if err != nil {
				t.Fatal(err)
			}
			key := "name"
			if name == "show_schedule" {
				key = "id"
			}
			if err := resolved.Validate(map[string]any{key: "対象の識別子"}); err != nil {
				t.Fatal(err)
			}
			for _, args := range []map[string]any{{}, {key: 1}, {key: "対象", "extra": "余分な項目"}} {
				if err := resolved.Validate(args); err == nil {
					t.Fatal("不正な引数をスキーマが受理しました", args)
				}
			}
		})
	}
}

func TestScheduleListAndShowThroughAIExecutor(t *testing.T) {
	service, err := schedules.New(filepath.Join(t.TempDir(), "schedules.json"), func(context.Context, schedules.Delivery) error {
		t.Fatal("一覧・詳細取得で処理を実行しました")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	action, err := store.Save("", actions.Spec{Name: "schedule_fixture", Description: "確認用", ShortDescription: "確認用の予定", Parameters: json.RawMessage(`{"type":"object","properties":{"event":{"type":"object"}},"required":["event"]}`), Script: `throw new Error("参照だけ");`})
	if err != nil {
		t.Fatal(err)
	}
	runtime := &actions.Runtime{Store: store}
	service.SetActions(runtime.List)
	reg := New(Config{Schedules: service, Actions: runtime})
	executor := execution.NewDynamic(reg.AIHandlers)
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(args)
		result := executor.Execute(context.Background(), types.ToolRequest{Name: name, Arguments: raw})
		var out map[string]any
		if err := json.Unmarshal(result.Output, &out); err != nil {
			t.Fatal(err)
		}
		if out["error"] != nil {
			t.Fatal(name, out)
		}
		return out
	}
	registered := call("register_schedule", map[string]any{
		"action_id": action.ID,
		"trigger":   map[string]any{"type": "after", "seconds": 3600},
	})["schedule"]
	listed := call("list_schedules", map[string]any{})
	rows := listed["schedules"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["description"] != "確認用の予定" {
		t.Fatal(listed)
	}
	shown := call("show_schedule", map[string]any{"id": rows[0].(map[string]any)["id"]})
	if !reflect.DeepEqual(shown["schedule"], registered) {
		t.Fatal(shown)
	}
}
