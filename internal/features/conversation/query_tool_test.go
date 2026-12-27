package conversation

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestQueryConversationHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	history, err := conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	add := func(id, source, title, role, text string, offset time.Duration) {
		t.Helper()
		if err := history.Append(types.ConversationInput{ID: id, Source: source, Title: title, Role: role, CreatedAt: base.Add(offset), Record: types.ConversationRecord{Text: text}, ConversationFlags: types.ConversationFlags{RetainTitleOnly: source == "external_event"}}); err != nil {
			t.Fatal(err)
		}
	}
	add("first", "external_event", "user_location", types.RoleSystem, `{"name":"user_location","payload":{"place":"外出中"}}`, time.Minute)
	add("second", "external_event", "user_location", types.RoleSystem, `{"name":"user_location","payload":{"place":"自宅"}}`, 2*time.Minute)
	add("other-name", "external_event", "iphone_activity", types.RoleSystem, "unlocked", 3*time.Minute)
	add("other-source", "custom_event", "user_location", types.RoleSystem, "different source", 4*time.Minute)
	add("user", "voice", "speech", types.RoleUser, "こんにちは", 7*time.Hour)
	model, past, _ := history.ModelConversationSnapshot()
	if past != 4 || model[1].TextRecord().Text != "" || model[1].Title != "user_location" || history.Snapshot()[1].TextRecord().Text == "" {
		t.Fatal("モデル向けの履歴だけ本文を省く必要があります", model, past)
	}
	if err := history.ArchivePrefix(history.Snapshot()); err != nil {
		t.Fatal(err)
	}
	history, err = conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	// 追加順の時刻が前後していてもcreated_atで並べ替える。
	add("late", "external_event", "user_location", types.RoleSystem, "older", 90*time.Second)
	tool := &QueryTool{History: history}
	check := func(args map[string]any, ids ...string) []map[string]any {
		t.Helper()
		result, err := tool.Run(t.Context(), args)
		if err != nil {
			t.Fatal(err)
		}
		rows := result["records"].([]map[string]any)
		if rows == nil || len(rows) != len(ids) {
			t.Fatalf("records=%#v want=%v", rows, ids)
		}
		for i, id := range ids {
			if rows[i]["id"] != id {
				t.Fatalf("records=%#v want=%v", rows, ids)
			}
		}
		return rows
	}
	rows := check(map[string]any{"where": map[string]any{"source": "external_event", "title": "user_location"}, "limit": 1}, "second")
	if rows[0]["created_at"] != base.Add(2*time.Minute) || rows[0]["text"] != `{"name":"user_location","payload":{"place":"自宅"}}` {
		t.Fatalf("record=%#v", rows[0])
	}
	check(map[string]any{"where": map[string]any{"source": "external_event", "title": "user_location"}, "order": "created_at asc"}, "first", "late", "second")
	check(map[string]any{"where": map[string]any{"source": "external_event", "title": "user_location", "created_at": map[string]any{"gte": base.Add(time.Minute).Format(time.RFC3339Nano), "lt": base.Add(2 * time.Minute).Format(time.RFC3339Nano)}}}, "late", "first")
	check(map[string]any{"where": map[string]any{"role": "user"}}, "user")
	check(map[string]any{"where": map[string]any{"source": "missing"}})
	check(map[string]any{"where": map[string]any{}, "limit": 2}, "user", "other-source")
}

func TestQueryConversationHistoryLimitAndValidation(t *testing.T) {
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		if err := history.Append(types.ConversationInput{ID: time.Unix(int64(i), 0).String(), CreatedAt: time.Unix(int64(i), 0), Role: types.RoleSystem, Record: types.ConversationRecord{Text: "data"}}); err != nil {
			t.Fatal(err)
		}
	}
	tool := &QueryTool{History: history}
	got, err := tool.Run(t.Context(), map[string]any{"where": map[string]any{}})
	if err != nil || len(got["records"].([]map[string]any)) != defaultQueryLimit {
		t.Fatalf("got=%#v err=%v", got, err)
	}
	for _, args := range []map[string]any{
		{}, {"where": nil}, {"where": map[string]any{"unknown": "x"}}, {"where": map[string]any{"source": 1}},
		{"where": map[string]any{"created_at": map[string]any{"lt": "bad"}}},
		{"where": map[string]any{"created_at": map[string]any{"unknown": "2026-12-23T00:00:00Z"}}},
		{"where": map[string]any{}, "order": "title asc"}, {"where": map[string]any{}, "limit": 0},
		{"where": map[string]any{}, "limit": 101}, {"where": map[string]any{}, "limit": 1.5},
		{"where": map[string]any{}, "group_by": "source"},
	} {
		if _, err := tool.Run(t.Context(), args); err == nil {
			t.Fatalf("invalid query accepted: %#v", args)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tool.Run(ctx, map[string]any{"where": map[string]any{}}); err == nil {
		t.Fatal("cancelled query accepted")
	}
}
