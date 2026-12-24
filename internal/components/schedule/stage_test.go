package schedule

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// 購読可能な記録だけで、trigger.source が一致するスケジュールが動き、event に記録の中身が渡る。
func TestSubscribableRecordRunsMatchingSchedule(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ran := make(chan schedules.Delivery, 4)
	service, err := schedules.New(filepath.Join(t.TempDir(), "schedules.json"), func(_ context.Context, d schedules.Delivery) error {
		ran <- d
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	service.SetActions(func() []actions.Action {
		return []actions.Action{{ID: "test", Kind: "custom", Spec: actions.Spec{Name: "test", Parameters: json.RawMessage(`{"type":"object","properties":{"event":{"type":"object"}},"required":["event"]}`)}}}
	})
	service.SetSources(map[string]string{"user_location": "場所が変わった"})
	if _, err := service.Create(schedules.Spec{ActionID: "test", Trigger: schedules.Trigger{Source: "user_location", Title: "自宅"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	s := New(service)
	go s.Stage().Run(ctx)
	created := time.Date(2026, 11, 15, 18, 0, 0, 0, time.UTC)
	record := types.EventScheduleTrigger{Source: "user_location", Title: "自宅", Text: "変わった", Metadata: map[string]any{"place": "自宅", "previous_place": "会社"}, CreatedAt: created}
	s.Stage().Upstream <- types.EventConversationInput{}
	other := record
	other.Source = "web_search"
	s.Stage().Upstream <- other
	other = record
	other.Title = "外出中"
	s.Stage().Upstream <- other
	s.Stage().Upstream <- record
	select {
	case d := <-ran:
		var payload map[string]any
		if err := json.Unmarshal(d.Event, &payload); err != nil {
			t.Fatal(err)
		}
		metadata, _ := payload["metadata"].(map[string]any)
		if payload["source"] != "user_location" || payload["title"] != "自宅" || payload["text"] != "変わった" ||
			metadata["place"] != "自宅" || metadata["previous_place"] != "会社" || payload["created_at"] != "2026-11-15T18:00:00Z" {
			t.Fatalf("event の中身が不正: %s", d.Event)
		}
	case <-ctx.Done():
		t.Fatal("スケジュールが動きません")
	}
	select {
	case d := <-ran:
		t.Fatalf("余計にスケジュールが動きました: %#v", d)
	case <-time.After(100 * time.Millisecond):
	}
}

// スケジュールの実行結果は記録係（conversationrecorder）へ流し、購読可能にはしない。
func TestDeliverEmitsNonSubscribableInput(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	service, err := schedules.New(filepath.Join(t.TempDir(), "schedules.json"), nil)
	if err != nil {
		t.Fatal(err)
	}
	s := New(service)
	go s.Stage().Run(ctx)
	if err := s.Deliver(ctx, types.ConversationInput{ID: "r", Record: types.ConversationRecord{}, ConversationFlags: types.ConversationFlags{Subscribable: true, ModelShouldRespond: true}}); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-s.Stage().Downstream:
		input, ok := e.(types.EventConversationInput)
		if !ok || input.ConversationInput.ID != "r" || input.Subscribable || !input.ModelShouldRespond {
			t.Fatalf("流れたイベントが不正: %#v", e)
		}
	case <-ctx.Done():
		t.Fatal("実行結果が流れません")
	}
}
