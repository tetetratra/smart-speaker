package schedules

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestListScheduleIdentifiersAndShowDetails(t *testing.T) {
	service, err := newTestService(filepath.Join(t.TempDir(), "schedules.json"), func(context.Context, Delivery) error { t.Fatal("参照だけで実行した"); return nil })
	if err != nil {
		t.Fatal(err)
	}
	list := &Tool{Service: service, Operation: "list_schedules"}
	out, err := list.Run(context.Background(), map[string]any{})
	raw, _ := json.Marshal(out)
	if err != nil || string(raw) != `{"schedules":[]}` {
		t.Fatal(string(raw), err)
	}
	now := time.Now()
	one, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{AfterSeconds: 3600}}, now)
	if err != nil {
		t.Fatal(err)
	}
	two, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{AfterSeconds: 7200}}, now)
	if err != nil {
		t.Fatal(err)
	}
	out, err = list.Run(context.Background(), map[string]any{})
	raw, _ = json.Marshal(out)
	var rows struct {
		Schedules []map[string]any `json:"schedules"`
	}
	if err != nil || json.Unmarshal(raw, &rows) != nil || len(rows.Schedules) != 2 || rows.Schedules[0]["id"] != one.ID || rows.Schedules[1]["id"] != two.ID || rows.Schedules[0]["action_id"] != "first" {
		t.Fatal(string(raw), err)
	}
	show := &Tool{Service: service, Operation: "show_schedule"}
	out, err = show.Run(context.Background(), map[string]any{"id": one.ID})
	if err != nil || !reflect.DeepEqual(out["schedule"], one) {
		t.Fatal(out, err)
	}
	if err := service.Delete(one.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := show.Run(context.Background(), map[string]any{"id": one.ID}); err == nil {
		t.Fatal("削除済みのIDを受理")
	}
	for _, args := range []map[string]any{{}, {"id": ""}, {"id": "missing"}, {"id": 1}, {"name": "first"}} {
		if out, err := show.Run(context.Background(), args); err == nil {
			t.Fatal(args, out)
		}
	}
}
