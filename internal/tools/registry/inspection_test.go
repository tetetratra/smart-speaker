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

func TestRegistryInspectionToolsRequireNames(t *testing.T) {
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
			if err := resolved.Validate(map[string]any{"name": "対象の名前"}); err != nil {
				t.Fatal(err)
			}
			for _, args := range []map[string]any{{}, {"name": 1}, {"name": "対象", "id": "余分な項目"}} {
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
	reg := New(Config{Schedules: service})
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
		"name": "確認用の予定", "script": "throw new Error('参照だけ');",
		"trigger": map[string]any{"type": "after", "seconds": 3600},
	})["schedule"]
	listed := call("list_schedules", map[string]any{})
	if !reflect.DeepEqual(listed["schedules"], []any{"確認用の予定"}) {
		t.Fatal(listed)
	}
	shown := call("show_schedule", map[string]any{"name": listed["schedules"].([]any)[0]})
	if !reflect.DeepEqual(shown["schedules"], []any{registered}) {
		t.Fatal(shown)
	}
}
