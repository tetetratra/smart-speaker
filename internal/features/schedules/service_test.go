package schedules

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func stamp(s string) time.Time { t, _ := time.Parse(time.RFC3339, s); return t }
func TestCronAndTimezone(t *testing.T) {
	for _, tt := range []struct{ now, cron, want string }{
		{"2026-11-06T07:59:00+09:00", "0 8 * * 1-5", "2026-11-06T08:00:00+09:00"},
		{"2026-11-06T08:00:00+09:00", "0 8 * * 1-5", "2026-11-09T08:00:00+09:00"},
		{"2026-11-06T23:59:00+09:00", "0 0 * * *", "2026-11-07T00:00:00+09:00"},
	} {
		next, err := (Trigger{Cron: tt.cron, Timezone: "Asia/Tokyo"}).next(stamp(tt.now), true)
		if err != nil || !next.Equal(stamp(tt.want)) {
			t.Fatal(next, err, tt.want)
		}
	}
	for _, trigger := range []Trigger{{Cron: "bad"}, {Cron: "* * * * *", AfterSeconds: 5}, {Timezone: "bad-zone", AfterSeconds: 5}, {At: stamp("2020-01-01T00:00:00Z")}, {AfterSeconds: -1}} {
		if _, err := trigger.next(time.Now(), true); err == nil {
			t.Fatal("不正なスケジュールを受理しました", trigger)
		}
	}
}
func TestPersistedOneShotRunsOnlyOnceAndRetainsAction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedules.json")
	var deliveries []Delivery
	deliver := func(_ context.Context, d Delivery) error { deliveries = append(deliveries, d); return nil }
	service, err := newTestService(path, deliver)
	if err != nil {
		t.Fatal(err)
	}
	now := stamp("2026-11-06T08:00:00+09:00")
	schedule, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{AfterSeconds: 600}}, now)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := newTestService(path, deliver)
	if err != nil {
		t.Fatal(err)
	}
	if restored.List()[0].ID != schedule.ID || !restored.List()[0].NextRunAt.Equal(now.Add(10*time.Minute)) {
		t.Fatal(restored.List())
	}
	_ = restored.RunDue(context.Background(), now.Add(9*time.Minute))
	if len(deliveries) != 0 {
		t.Fatal("実行日時の前に実行しました")
	}
	_ = restored.RunDue(context.Background(), now.Add(10*time.Minute))
	again, err := newTestService(path, deliver)
	if err != nil {
		t.Fatal(err)
	}
	_ = again.RunDue(context.Background(), now.Add(time.Hour))
	if len(deliveries) != 1 || deliveries[0].ActionID != "first" {
		t.Fatal(deliveries)
	}
	var event Event
	if err := json.Unmarshal(deliveries[0].Event, &event); err != nil || event.Source != "schedule" || !event.CreatedAt.Equal(now.Add(10*time.Minute)) || event.Metadata == nil {
		t.Fatal(event, err)
	}
	if len(again.List()) != 0 {
		t.Fatal("実行済みの日時指定のスケジュールが残りました", again.List())
	}
}
func TestFailedOneShotIsAlsoDeleted(t *testing.T) {
	service, _ := newTestService(filepath.Join(t.TempDir(), "schedules.json"), func(context.Context, Delivery) error { return errors.New("受付できません") })
	now := stamp("2026-11-06T08:00:00+09:00")
	if _, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{AfterSeconds: 60}}, now); err != nil {
		t.Fatal(err)
	}
	if err := service.RunDue(context.Background(), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(service.List()) != 0 {
		t.Fatal(service.List())
	}
}
func TestMissedCronCoalescesAndConcurrentTicksDoNotDuplicate(t *testing.T) {
	var count atomic.Int32
	service, _ := newTestService(filepath.Join(t.TempDir(), "schedules.json"), func(context.Context, Delivery) error {
		count.Add(1)
		return nil
	})
	now := stamp("2026-11-02T07:00:00+09:00")
	_, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{Cron: "0 8 * * 1-5"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	missed := stamp("2026-11-05T10:00:00+09:00")
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := service.RunDue(context.Background(), missed); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if count.Load() != 1 || !service.List()[0].NextRunAt.Equal(stamp("2026-11-06T08:00:00+09:00")) {
		t.Fatal(count.Load(), service.List())
	}
}
func TestFailedPersistenceDoesNotExecuteAndCRUDPersists(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Join(dir, "blocked")
	path := filepath.Join(parent, "schedules.json")
	var count int
	service, _ := newTestService(path, func(context.Context, Delivery) error { count++; return errors.New("受付できません") })
	_ = os.WriteFile(parent, []byte("保存を妨げるファイル"), 0600)
	spec := Spec{ActionID: "first", Trigger: Trigger{AfterSeconds: 1}}
	now := time.Now()
	if _, err := service.Create(spec, now); err == nil || len(service.List()) != 0 {
		t.Fatal("保存失敗のスケジュールが残りました")
	}
	_ = os.Remove(parent)
	spec.Trigger = Trigger{Cron: "* * * * *"}
	schedule, err := service.Create(spec, now)
	if err != nil {
		t.Fatal(err)
	}
	spec.ActionID = "second"
	if _, err := service.Update(schedule.ID, spec, now); err != nil {
		t.Fatal(err)
	}
	if err := service.RunDue(context.Background(), now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if service.List()[0].LastStatus != "failed" || service.List()[0].LastError == "" {
		t.Fatal(service.List())
	}
	if err := service.Delete(schedule.ID); err != nil {
		t.Fatal(err)
	}
	restored, err := newTestService(path, nil)
	if err != nil || len(restored.List()) != 0 {
		t.Fatal(err, restored.List())
	}
}
func TestPastAtErrorIncludesCurrentTime(t *testing.T) {
	now := stamp("2026-11-07T11:40:00+09:00")
	_, err := (Trigger{At: stamp("2026-11-07T02:37:00Z"), Timezone: "Asia/Tokyo"}).next(now, true)
	want := "過去の日時です（指定: 2026-11-07T11:37:00+09:00、現在: 2026-11-07T11:40:00+09:00）。現在より後の日時を指定してください"
	if err == nil || err.Error() != want {
		t.Fatal(err)
	}
}

func TestActionValidationRejectsUnknownAndOldFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedules.json")
	service, err := newTestService(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(Spec{ActionID: "missing", Trigger: Trigger{AfterSeconds: 10}}, time.Now()); err == nil {
		t.Fatal("存在しないアクションを保存しました")
	}
	if err := os.WriteFile(path, []byte(`[{"id":"old","name":"旧スケジュール","instruction":"古い指示","trigger":{"cron":"* * * * *"}}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := newTestService(path, nil); err == nil {
		t.Fatal("旧形式を受け付けました")
	}
}

func TestSourceScheduleRunsOnMatchingRecordAndRemains(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedules.json")
	var deliveries []Delivery
	service, err := newTestService(path, func(_ context.Context, d Delivery) error { deliveries = append(deliveries, d); return nil })
	if err != nil {
		t.Fatal(err)
	}
	now := stamp("2026-11-06T08:00:00+09:00")
	if _, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{Source: "user_location"}}, now); err == nil {
		t.Fatal("購読できないsourceを受理しました")
	}
	service.SetSources(map[string]string{"user_location": "場所が変わった"})
	schedule, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{Source: "user_location"}}, now)
	if err != nil || !schedule.NextRunAt.IsZero() {
		t.Fatal(schedule, err)
	}
	if _, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{Source: "user_location", Cron: "0 8 * * *"}}, now); err == nil {
		t.Fatal("sourceとcronの二重指定を受理しました")
	}
	// 時刻では動かない。
	if err := service.RunDue(context.Background(), now.Add(24*time.Hour)); err != nil || len(deliveries) != 0 {
		t.Fatal(deliveries, err)
	}
	// 別の Source の記録では動かない。
	if err := service.HandleRecord(context.Background(), "web_search", "", nil, now); err != nil || len(deliveries) != 0 {
		t.Fatal(deliveries, err)
	}
	for i := range 2 {
		if err := service.HandleRecord(context.Background(), "user_location", "", []byte(`{"n":1}`), now.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if len(deliveries) != 2 || deliveries[0].ID != schedule.ID || string(deliveries[0].Event) != `{"n":1}` {
		t.Fatal(deliveries)
	}
	// 動いたあとも消えず、結果が記録される。再起動後も読み込める。
	reloaded, err := newTestService(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	schedules := reloaded.List()
	if len(schedules) != 1 || schedules[0].LastStatus != "succeeded" || schedules[0].Trigger.Source != "user_location" {
		t.Fatal(schedules)
	}
}

func TestSourceAndTitleScheduleMatchesBeforeRunning(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schedules.json")
	var deliveries []Delivery
	service, err := newTestService(path, func(_ context.Context, d Delivery) error { deliveries = append(deliveries, d); return nil })
	if err != nil {
		t.Fatal(err)
	}
	service.SetSources(map[string]string{"external_event": "外部イベント"})
	now := stamp("2026-12-24T17:40:00+09:00")
	schedule, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{Source: "external_event", Title: "user_location"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	all, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{Source: "external_event"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(Spec{ActionID: "first", Trigger: Trigger{Cron: "0 8 * * *", Title: "user_location"}}, now); err == nil {
		t.Fatal("時刻指定のtitleを受理しました")
	}
	if err := service.HandleRecord(context.Background(), "external_event", "iphone_in_use", []byte(`{"title":"iphone_in_use"}`), now); err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != 1 || deliveries[0].ID != all.ID {
		t.Fatalf("別のイベントで帰宅スケジュールが動きました: %v", deliveries)
	}
	for _, s := range service.List() {
		if s.ID == schedule.ID && (!s.LastRunAt.IsZero() || s.LastStatus != "scheduled") {
			t.Fatalf("未一致なのに実行状態が変わりました: %v", s)
		}
	}
	// 保存・再読込しても同じ条件で判定する。
	service, err = newTestService(path, func(_ context.Context, d Delivery) error { deliveries = append(deliveries, d); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := service.HandleRecord(context.Background(), "external_event", "user_location", []byte(`{"title":"user_location"}`), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != 3 {
		t.Fatalf("一致したときの実行数が不正: %v", deliveries)
	}
	found := false
	for _, d := range deliveries[1:] {
		if d.ID == schedule.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("一致した帰宅スケジュールが動きません")
	}
	if err := service.Test(context.Background(), schedule.ID, []byte(`{"title":"iphone_in_use"}`)); err == nil {
		t.Fatal("異なるtitleのテストを受理しました")
	}
	if err := service.Test(context.Background(), schedule.ID, []byte(`{"metadata":{}}`)); err != nil {
		t.Fatal(err)
	}
	var event map[string]any
	if err := json.Unmarshal(deliveries[len(deliveries)-1].Event, &event); err != nil || event["title"] != "user_location" || event["source"] != "external_event" {
		t.Fatal(event, err)
	}
}
