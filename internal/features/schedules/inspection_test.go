package schedules

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestListScheduleNamesAndShowAllMatchingDetails(t *testing.T) {
	service, err := New(filepath.Join(t.TempDir(), "schedules.json"), func(context.Context, Delivery) error {
		t.Fatal("詳細取得でスケジュールを実行しました")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	list := &Tool{Service: service, Operation: "list_schedules"}
	out, err := list.Run(context.Background(), map[string]any{})
	raw, _ := json.Marshal(out)
	if err != nil || string(raw) != `{"schedules":[]}` {
		t.Fatal(string(raw), err)
	}
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	var expected []Schedule
	for _, spec := range []Spec{
		{Name: "朝の準備", Script: `throw new Error("参照だけ");`, Trigger: Trigger{AfterSeconds: 3600}},
		{Name: "朝の準備", Script: `throw new Error("別の定義");`, Trigger: Trigger{AfterSeconds: 7200}},
		{Name: "別の予定", Script: `throw new Error("対象外");`, Trigger: Trigger{Cron: "0 8 * * *", Timezone: "Asia/Tokyo"}},
	} {
		schedule, err := service.Create(spec, now)
		if err != nil {
			t.Fatal(err)
		}
		if spec.Name == "朝の準備" {
			expected = append(expected, schedule)
		}
	}
	out, err = list.Run(context.Background(), map[string]any{})
	if err != nil || !reflect.DeepEqual(out["schedules"], []string{"朝の準備", "朝の準備", "別の予定"}) {
		t.Fatal(out, err)
	}
	show := &Tool{Service: service, Operation: "show_schedule"}
	out, err = show.Run(context.Background(), map[string]any{"name": "朝の準備"})
	if err != nil || !reflect.DeepEqual(out["schedules"], expected) {
		t.Fatal("同名の全件の定義・ID・実行状態が返っていません", out, err)
	}
	before := service.List()
	if len(before) != 3 || !reflect.DeepEqual(before[0:2], expected) {
		t.Fatal("詳細取得で保存内容を変更しました", before)
	}
	if err := service.Delete(expected[0].ID); err != nil {
		t.Fatal(err)
	}
	out, err = show.Run(context.Background(), map[string]any{"name": "朝の準備"})
	if err != nil || !reflect.DeepEqual(out["schedules"], expected[1:]) {
		t.Fatal("詳細のIDで同名の1件だけを削除できません", out, err)
	}
}

func TestShowScheduleRejectsMissingAndUnknownNames(t *testing.T) {
	service, err := New(filepath.Join(t.TempDir(), "schedules.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	show := &Tool{Service: service, Operation: "show_schedule"}
	for _, args := range []map[string]any{
		{}, {"name": ""}, {"name": "missing"}, {"name": 1}, {"unknown": "予定"},
	} {
		if out, err := show.Run(context.Background(), args); err == nil {
			t.Fatalf("不正な名前指定を受け付けました: %#v -> %#v", args, out)
		}
	}
}
