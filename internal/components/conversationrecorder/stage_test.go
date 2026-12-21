package conversationrecorder

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func testStage(t *testing.T) *stage {
	t.Helper()
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "conversation_history.json"))
	if err != nil {
		t.Fatal(err)
	}
	return &stage{node: &graph.Stage{Downstream: make(chan types.Event, 20)}, history: history, seen: map[string]bool{}}
}

func TestKnownRecordsAreSavedThenForwardedToFlow(t *testing.T) {
	s := testStage(t)
	for _, id := range []string{"speech", "reply"} {
		s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{Record: types.ConversationRecord{ID: id, Role: types.RoleUser, Text: id}, ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, UserAlreadyKnows: true}}})
	}
	// 記録は足すだけで、届いた順に並ぶ。
	records := s.history.Snapshot()
	if len(records) != 2 || records[0].ID != "speech" || records[1].ID != "reply" {
		t.Fatal(records)
	}
	// 会話の流れが次を決められるよう、保存した記録をそのまま流す。
	for _, id := range []string{"speech", "reply"} {
		e := nextForwarded(s).(types.EventConversationInput)
		if e.Record.ID != id || !e.ModelAlreadyKnows {
			t.Fatal(e)
		}
	}
}

func TestInputIsSavedBeforeForwardingAndDeliveryIsNotStored(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		s := testStage(t)
		raw := json.RawMessage(`{"schedule_id":"s1"}`)
		if quiet {
			raw = json.RawMessage(`{"delivery":"history_only","schedule_id":"s1"}`)
		}
		e := types.EventConversationInput{ConversationInput: types.ExternalInput(types.ConversationRecord{ID: "result", Role: types.RoleBackground, Source: "web_search", Title: "天気", Text: "検索結果"}, raw)}
		s.handle(context.Background(), e)
		s.handle(context.Background(), e)
		forwarded := nextForwarded(s)
		records := s.history.Snapshot()
		if !types.Is[types.EventConversationInput](forwarded) || forwarded.(types.EventConversationInput).ConversationInput.ModelShouldRespond == quiet || len(records) != 1 || records[0].Text != "検索結果" {
			t.Fatal(forwarded, records)
		}
		metadata := records[0].Metadata["context"].(string)
		if strings.Contains(metadata, "delivery") || !strings.Contains(metadata, "s1") {
			t.Fatal(metadata)
		}
		if records[0].Title != "天気" || !records[0].External {
			t.Fatal("表示用のタイトルと外部からの入力の印を記録に持つ必要があります", records[0])
		}
		for len(s.node.Downstream) > 0 {
			if e := <-s.node.Downstream; !types.Is[types.EventConversationRecordAdded](e) {
				t.Fatal("再送を二度配信しました", e)
			}
		}
	}
}

// nextForwarded は、画面への記録の通知を飛ばして、realtime へ渡すイベントを取り出す。
func nextForwarded(s *stage) types.Event {
	for {
		if e := <-s.node.Downstream; !types.Is[types.EventConversationRecordAdded](e) {
			return e
		}
	}
}

// 全記録と表示判定の印を送り、画面側で表示先を決められるようにする。
func TestAllRecordsAndVisibilityAreSentToScreen(t *testing.T) {
	s := testStage(t)
	for _, input := range []types.ConversationInput{
		{Record: types.ConversationRecord{ID: "user", Role: types.RoleUser, Text: "こんにちは"}, ConversationFlags: types.ConversationFlags{UserAlreadyKnows: true}},
		{Record: types.ConversationRecord{ID: "agent", Role: types.RoleAgent, Text: "はい"}, ConversationFlags: types.ConversationFlags{UserAlreadyKnows: true}},
		{Record: types.ConversationRecord{ID: "interrupted", Role: types.RoleSystem, Text: "遮られた"}, ConversationFlags: types.ConversationFlags{UserAlreadyKnows: true}},
		{Record: types.ConversationRecord{ID: "tool", Role: types.RoleTool, Source: "set_whiteboard", CallID: "c1"}},
	} {
		input.ModelAlreadyKnows = true
		s.handle(context.Background(), types.EventConversationInput{ConversationInput: input})
	}
	var sent []string
	for len(s.node.Downstream) > 0 {
		if e, ok := (<-s.node.Downstream).(types.EventConversationRecordAdded); ok {
			sent = append(sent, e.ConversationRecord.ID)
			if e.ConversationFlags == nil || e.UserAlreadyKnows != (e.ID != "tool") {
				t.Fatal("表示判定が失われました", e)
			}
		}
	}
	if strings.Join(sent, ",") != "user,agent,interrupted,tool" {
		t.Fatal(sent)
	}
	if len(s.history.Snapshot()) != 4 {
		t.Fatal("会話の記録も保存する必要があります", s.history.Snapshot())
	}
}

// ツールの結果などの長い記録は、本文の先頭だけをログに出す。
func TestRecordSummaryTruncatesLongText(t *testing.T) {
	short := recordSummary(types.ConversationRecord{Role: types.RoleUser, Source: "realtime", GenerationID: 3, Text: "おはよう"})
	if short != `role=user source=realtime generation=3 text="おはよう" chars=4` {
		t.Fatal(short)
	}
	long := recordSummary(types.ConversationRecord{Role: types.RoleTool, Source: "web_search", Text: strings.Repeat("あ", 100)})
	if long != `role=tool source=web_search generation=0 text="`+strings.Repeat("あ", summaryChars)+`…" chars=100` {
		t.Fatal(long)
	}
}

func TestInputFlagsAreSavedAndSentToScreen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"records":[{"ID":"old"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	history, err := conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s := testStage(t)
	s.history = history
	for _, input := range []types.ConversationInput{
		{Record: types.ConversationRecord{ID: "zero"}},
		{Record: types.ConversationRecord{ID: "known"}, ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, UserAlreadyKnows: true}},
		{Record: types.ConversationRecord{ID: "event"}, ConversationFlags: types.ConversationFlags{ModelShouldRespond: true, Subscribable: true, RetainTitleOnly: true}},
		{Record: types.ConversationRecord{ID: "memo"}, ConversationFlags: types.ConversationFlags{RealtimeContext: true}},
	} {
		s.handle(t.Context(), types.EventConversationInput{ConversationInput: input})
		screen := (<-s.node.Downstream).(types.EventConversationRecordAdded)
		forwarded := (<-s.node.Downstream).(types.EventConversationInput)
		if screen.ID != input.Record.ID || screen.ConversationFlags == nil || *screen.ConversationFlags != input.ConversationFlags {
			t.Fatal("入力の値をそのまま配信していません", screen)
		}
		if forwarded.ModelAlreadyKnows != input.ModelAlreadyKnows || forwarded.ModelShouldRespond != input.ModelShouldRespond ||
			forwarded.UserAlreadyKnows != input.UserAlreadyKnows || forwarded.Subscribable != input.Subscribable || forwarded.RealtimeContext != input.RealtimeContext {
			t.Fatal("配送に使うフラグが変わりました", forwarded)
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var disk struct {
		Records []map[string]any `json:"records"`
	}
	if err := json.Unmarshal(raw, &disk); err != nil || len(disk.Records) != 5 {
		t.Fatalf("保存されたJSONが不正です: %s (%v)", raw, err)
	}
	keys := []string{"model_already_knows", "model_should_respond", "user_already_knows", "subscribable", "realtime_context"}
	values := [][]bool{{false, false, false, false, false}, {true, false, true, false, false}, {false, true, false, true, false}, {false, false, false, false, true}}
	for j, key := range keys {
		if _, exists := disk.Records[0][key]; exists {
			t.Fatal("旧記録に値を補っています", key)
		}
		for i, want := range values {
			if got := disk.Records[i+1][key]; got != want[j] {
				t.Fatalf("履歴の %s = %v, want %t", key, got, want[j])
			}
		}
	}
	reopened, err := conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	records, _, _, flags := reopened.ConversationSnapshotWithFlags()
	if _, ok := flags[records[0].ID]; ok || flags[records[1].ID].RealtimeContext ||
		!flags[records[2].ID].UserAlreadyKnows || !flags[records[3].ID].Subscribable || !flags[records[3].ID].RetainTitleOnly || !flags[records[4].ID].RealtimeContext {
		t.Fatal("未記録と false の区別、または保存し直した値が壊れています", flags)
	}
}

func TestLateShellResultIsSavedAndForwardedInFull(t *testing.T) {
	s := testStage(t)
	start := time.Unix(10, 0)
	bring := func(record types.ConversationRecord, titleOnly bool) types.EventConversationInput {
		in := types.ExternalInput(record, json.RawMessage(`{"reply_to":"sample-peer"}`))
		in.RetainTitleOnly = titleOnly
		s.handle(context.Background(), types.EventConversationInput{ConversationInput: in})
		return nextForwarded(s).(types.EventConversationInput)
	}
	bring(types.ConversationRecord{ID: "old", Role: types.RoleUserPost, Text: "元の会話", CreatedAt: start}, false)
	bring(types.ConversationRecord{ID: "started", Title: "run_shell", Role: types.RoleTool, Source: "run_shell", Text: "受付", StartedAt: start.Add(time.Second), CreatedAt: start.Add(time.Second)}, true)
	bring(types.ConversationRecord{ID: "new", Role: types.RoleUserPost, Text: "新しい会話", CreatedAt: start.Add(conversationhistory.ChunkGap)}, false)
	done := bring(types.ConversationRecord{ID: "done", Role: types.RoleBackground, Text: "切り詰めない全出力", StartedAt: start.Add(time.Second), CreatedAt: start.Add(conversationhistory.ChunkGap + 2*time.Second)}, false)
	if !done.ModelShouldRespond || done.Record.Text != "切り詰めない全出力" || !strings.Contains(done.Record.Metadata["context"].(string), "sample-peer") {
		t.Fatal(done)
	}
	got, past, boundary := s.history.ConversationSnapshot()
	if len(got) != 4 || past != 2 || got[0].ID != "old" || got[1].ID != "started" || got[1].Title != "run_shell" || got[1].Text != "" || got[2].ID != "new" || got[3].ID != "done" || got[3].Text != done.Record.Text || boundary != "new" {
		t.Fatal(got, past, boundary)
	}
	if len(s.node.Downstream) != 0 {
		t.Fatal("配信後に不要なイベントが残っています")
	}
}
