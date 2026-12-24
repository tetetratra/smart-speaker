package actions

import (
	"encoding/json"
	"testing"
)

func TestScheduledActionRequiresOnlyEventAndRejectsInvalidBindings(t *testing.T) {
	valid := Action{ID: "a", Kind: "custom", Spec: Spec{Name: "run", Parameters: json.RawMessage(`{"type":"object","properties":{"event":{"type":"object"}},"required":["event"]}`)}}
	if got, err := ScheduledAction([]Action{valid}, "a"); err != nil || got.Name != "run" {
		t.Fatal(got, err)
	}
	for _, schema := range []string{
		`{"type":"object","properties":{}}`,
		`{"type":"object","properties":{"event":{"type":"object"}}}`,
		`{"type":"object","properties":{"event":{"type":"string"}},"required":["event"]}`,
		`{"type":"object","properties":{"event":{"type":"object"},"text":{"type":"string"}},"required":["event"]}`,
	} {
		a := valid
		a.Parameters = json.RawMessage(schema)
		if _, err := ScheduledAction([]Action{a}, "a"); err == nil {
			t.Fatal("不適合な引数を受理", schema)
		}
	}
	renamed := valid
	renamed.Name = "renamed"
	if got, err := ScheduledAction([]Action{renamed}, "a"); err != nil || got.Name != "renamed" {
		t.Fatal(got, err)
	}
	if _, err := ScheduledAction(nil, "a"); err == nil {
		t.Fatal("削除済みアクションを受理")
	}
	duplicate := valid
	duplicate.ID = "b"
	if _, err := ScheduledAction([]Action{valid, duplicate}, "a"); err == nil {
		t.Fatal("重複名を受理")
	}
	disabled := valid
	disabled.Kind = "builtin"
	disabled.AICallable = false
	if _, err := ScheduledAction([]Action{disabled}, "a"); err != nil {
		t.Fatal("AI非公開の内蔵アクションを拒否", err)
	}
	disabled.NameConflict = true
	if _, err := ScheduledAction([]Action{disabled}, "a"); err == nil {
		t.Fatal("重複で実行不可の内蔵アクションを受理")
	}
}
