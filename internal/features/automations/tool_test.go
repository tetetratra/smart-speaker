package automations

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/tetetratra/smart-speaker/internal/features/automations/script"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestScriptExamplesRunWithDocumentedToolResults(t *testing.T) {
	for _, tt := range []struct {
		name, source, event string
		tools               []string
		reminders           int
	}{
		{"直接実行", directScriptExample, "", []string{"set_whiteboard"}, 0},
		{"リマインダー", remindScriptExample, "", nil, 1},
		{"28度以上", temperatureScriptExample, `{"metadata":{"temperature":28}}`, []string{"set_whiteboard"}, 1},
		{"28度未満", temperatureScriptExample, `{"metadata":{"temperature":27.9}}`, nil, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, operation := range []string{"register_job", "update_job"} {
				description := (&Tool{Operation: operation}).Definition()["description"].(string)
				if !strings.Contains(description, tt.source) {
					t.Fatal("実行した例がツール説明にありません", operation)
				}
			}
			var called []string
			reminders := 0
			runner := script.New(func(_ context.Context, req types.ToolRequest) types.ToolResultRecord {
				called = append(called, req.Name)
				var result map[string]any
				switch req.Name {
				case "set_whiteboard":
					result = map[string]any{"updated": true}
				default:
					t.Fatal("例が未定義ツールを呼びました", req.Name)
				}
				output, _ := json.Marshal(result)
				return types.ToolResultRecord{Output: output}
			}, func(_ context.Context, message types.ConversationInput) error {
				if message.ModelShouldRespond {
					reminders++
				}
				return nil
			})
			if err := runner.RunWithEvent(context.Background(), "example", "説明例", tt.source, json.RawMessage(tt.event)); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(called, tt.tools) || reminders != tt.reminders {
				t.Fatalf("呼出し=%v 通知=%d", called, reminders)
			}
		})
	}
}

// スキーマが混在した指定を拒否し、受理した指定を保存形式へ変換できることを確認する。
func TestToolScheduleSchemaAndPersistence(t *testing.T) {
	for _, operation := range []string{"register_job", "update_job"} {
		t.Run(operation, func(t *testing.T) {
			for _, tt := range []struct {
				name, schedule string
				want           Schedule
				valid          bool
			}{
				{"指定秒後", `{"type":"after","seconds":60}`, Schedule{AfterSeconds: 60}, true},
				{"指定日時", `{"type":"at","datetime":"2099-12-02T08:00:00+09:00"}`, Schedule{At: stamp("2099-12-02T08:00:00+09:00")}, true},
				{"繰り返し", `{"type":"cron","expression":"0 8 * * *","timezone":"Asia/Tokyo"}`, Schedule{Cron: "0 8 * * *", Timezone: "Asia/Tokyo"}, true},
				{"記録受信", `{"type":"event","source":"user_location"}`, Schedule{Source: "user_location"}, true},
				{"日時の混在", `{"type":"cron","expression":"0 8 * * *","timezone":"Asia/Tokyo","datetime":""}`, Schedule{}, false},
				{"秒数の混在", `{"type":"cron","expression":"0 8 * * *","timezone":"Asia/Tokyo","seconds":1}`, Schedule{}, false},
				{"記録の混在", `{"type":"cron","expression":"0 8 * * *","timezone":"Asia/Tokyo","source":"user_location"}`, Schedule{}, false},
				{"値なし", `{"type":"after"}`, Schedule{}, false},
				{"null", `{"type":"after","seconds":null}`, Schedule{}, false},
				{"種別なし", `{"seconds":60}`, Schedule{}, false},
				{"未知の種別", `{"type":"unknown","seconds":60}`, Schedule{}, false},
				{"未知の記録", `{"type":"event","source":"unknown"}`, Schedule{}, false},
				{"範囲外", `{"type":"after","seconds":0}`, Schedule{}, false},
				{"型不正", `{"type":"after","seconds":"60"}`, Schedule{}, false},
			} {
				t.Run(tt.name, func(t *testing.T) {
					path := filepath.Join(t.TempDir(), "jobs.json")
					service, err := New(path, nil)
					if err != nil {
						t.Fatal(err)
					}
					service.SetSources(map[string]string{"user_location": "居場所"})
					tool := &Tool{Service: service, Operation: operation}
					args := map[string]any{"name": "変更後", "script": directScriptExample}
					if operation == "update_job" {
						job, err := service.Create(Spec{Name: "変更前", Script: remindScriptExample, Schedule: Schedule{AfterSeconds: 120}}, time.Now())
						if err != nil {
							t.Fatal(err)
						}
						args["id"] = job.ID
					}
					var schedule any
					if err := json.Unmarshal([]byte(tt.schedule), &schedule); err != nil {
						t.Fatal(err)
					}
					args["schedule"] = schedule
					definition := tool.Definition()
					if definition["strict"] != true {
						t.Fatal("strictが有効ではありません")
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
					if err := resolved.Validate(args); (err == nil) != tt.valid {
						t.Fatalf("スキーマ検証=%v 有効=%v", err, tt.valid)
					}
					before := service.List()
					started := time.Now()
					_, err = tool.Run(context.Background(), args)
					finished := time.Now()
					if !tt.valid {
						if err == nil {
							t.Fatal("不正な引数を受理しました")
						}
						if !reflect.DeepEqual(before, service.List()) {
							t.Fatal("失敗した操作が予約を変更しました")
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					restored, err := New(path, nil)
					if err != nil {
						t.Fatal(err)
					}
					jobs := restored.List()
					if len(jobs) != 1 || jobs[0].Name != "変更後" {
						t.Fatalf("保存結果=%+v", jobs)
					}
					want := tt.want
					if want.Timezone == "" {
						want.Timezone = "Asia/Tokyo"
					}
					if want.AfterSeconds != 0 {
						delay := time.Duration(want.AfterSeconds) * time.Second
						if jobs[0].Schedule.At.Before(started.Add(delay)) || jobs[0].Schedule.At.After(finished.Add(delay)) {
							t.Fatalf("指定秒後の日時が不正です: %v", jobs[0].Schedule.At)
						}
						want.AfterSeconds = 0
						want.At = jobs[0].Schedule.At
					}
					if !jobs[0].Schedule.At.Equal(want.At) {
						t.Fatalf("指定日時=%v 期待=%v", jobs[0].Schedule.At, want.At)
					}
					want.At = jobs[0].Schedule.At
					if !reflect.DeepEqual(jobs[0].Schedule, want) {
						t.Fatalf("保存結果=%+v", jobs)
					}
				})
			}
		})
	}
}

func TestToolScheduleEventRequiresAvailableSources(t *testing.T) {
	definition := (&Tool{Operation: "register_job"}).Definition()
	raw, _ := json.Marshal(definition["parameters"])
	var schema jsonschema.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"name": "予約", "script": directScriptExample, "schedule": map[string]any{"type": "event", "source": "user_location"}}
	if err := resolved.Validate(args); err == nil {
		t.Fatal("購読元がないのにeventを受理しました")
	}
}

func TestJobToolsMeetStrictSchemaRequirements(t *testing.T) {
	service, err := New(filepath.Join(t.TempDir(), "jobs.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	service.SetSources(map[string]string{"user_location": "居場所"})
	var check func(*testing.T, map[string]any)
	check = func(t *testing.T, schema map[string]any) {
		t.Helper()
		if schema["type"] == "object" {
			if schema["additionalProperties"] != false {
				t.Fatal("追加のプロパティを許可しています")
			}
			props := schema["properties"].(map[string]any)
			required := schema["required"].([]string)
			keys := append([]string(nil), required...)
			sort.Strings(keys)
			if !reflect.DeepEqual(keys, sortedKeys(props)) && len(props) != 0 {
				t.Fatal("全項目が必須ではありません", required, props)
			}
			for _, prop := range props {
				check(t, prop.(map[string]any))
			}
		}
		if variants, ok := schema["anyOf"].([]any); ok {
			for _, variant := range variants {
				check(t, variant.(map[string]any))
			}
		}
	}
	for _, operation := range []string{"register_job", "update_job", "list_jobs", "delete_job", "test_job"} {
		t.Run(operation, func(t *testing.T) {
			definition := (&Tool{Operation: operation, Service: service}).Definition()
			if definition["strict"] != true {
				t.Fatal("strictが有効ではありません")
			}
			check(t, definition["parameters"].(map[string]any))
		})
	}
}

// test_jobが、eventの文字列を予約のテスト実行へ渡し、失敗をエラーとして返すことを確認する。
func TestTestJobTool(t *testing.T) {
	var delivered []Delivery
	service, err := New(filepath.Join(t.TempDir(), "jobs.json"), func(_ context.Context, d Delivery) error {
		delivered = append(delivered, d)
		if d.Script == `throw new Error("失敗")` {
			return errors.New("実行エラー")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	service.SetSources(map[string]string{"user_location": "居場所"})
	timed, err := service.Create(Spec{Name: "消灯", Script: `toolcall("light", {})`, Schedule: Schedule{AfterSeconds: 3600}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	eventJob, err := service.Create(Spec{Name: "帰宅", Script: `event.metadata.place`, Schedule: Schedule{Source: "user_location"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	failed, err := service.Create(Spec{Name: "失敗", Script: `throw new Error("失敗")`, Schedule: Schedule{Cron: "0 9 * * *"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	tool := &Tool{Service: service, Operation: "test_job"}
	for _, tc := range []struct {
		name, id, event string
		ok              bool
	}{
		{"時刻の予約", timed.ID, "", true},
		{"記録の予約", eventJob.ID, `{"metadata":{"place":"自宅"}}`, true},
		{"記録の予約にevent無し", eventJob.ID, "", false},
		{"記録の予約にJSON以外", eventJob.ID, "自宅", false},
		{"時刻の予約にevent", timed.ID, `{"metadata":{}}`, false},
		{"存在しない予約", "missing", "", false},
		{"スクリプトの失敗", failed.ID, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := tool.Run(context.Background(), map[string]any{"id": tc.id, "event": tc.event})
			if (err == nil) != tc.ok {
				t.Fatalf("out=%v err=%v", out, err)
			}
			if tc.ok && out["tested"] != true {
				t.Fatalf("out=%v", out)
			}
		})
	}
	if len(delivered) != 3 || !delivered[0].Test || !delivered[1].Test || delivered[1].ID != eventJob.ID {
		t.Fatalf("テスト経路が不正です: %+v", delivered)
	}
}
