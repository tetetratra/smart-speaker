package conversationrecorder

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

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
	return &stage{node: &graph.Stage{Downstream: make(chan types.Event, 20)}, history: history, seen: map[string]bool{}, unused: map[string]bool{}}
}

func TestKnownRecordsAreSavedThenForwardedToFlow(t *testing.T) {
	s := testStage(t)
	for _, id := range []string{"speech", "reply"} {
		s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{Record: types.ConversationRecord{ID: id, Role: types.RoleUser, Text: id}, ModelAlreadyKnows: true, UserAlreadyKnows: true}})
	}
	// 記録は足すだけで、届いた順に並ぶ。
	records := s.history.Snapshot()
	if len(records) != 2 || records[0].ID != "speech" || records[1].ID != "reply" {
		t.Fatal(records)
	}
	// 会話の流れが次を決められるよう、保存した記録をそのまま流す。
	for _, id := range []string{"speech", "reply"} {
		e := (<-s.node.Downstream).(types.EventConversationInput)
		if e.Record.ID != id || !e.ModelAlreadyKnows {
			t.Fatal(e)
		}
	}
}

func TestInputIsSavedBeforeForwardingAndDeliveryIsNotStored(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		s := testStage(t)
		raw := json.RawMessage(`{"automation_id":"job"}`)
		if quiet {
			raw = json.RawMessage(`{"delivery":"history_only","automation_id":"job"}`)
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
		if strings.Contains(metadata, "delivery") || !strings.Contains(metadata, "job") {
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

func TestIdlePassesOnlyUnusedRecordIDsAndKeepsHistory(t *testing.T) {
	s := testStage(t)
	var keep map[string]bool
	s.cfg.OnIdle = func(_ context.Context, unused map[string]bool) { keep = unused }
	for _, id := range []string{"used", "unused"} {
		s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ExternalInput(types.ConversationRecord{ID: id, Text: id}, nil)})
		<-s.node.Downstream
	}
	s.handle(context.Background(), types.EventConversationRecordsUsed{IDs: []string{"used"}})
	// 会話の時計から呼ばれる処理で、まだ応答に使っていない記録だけを残させる。
	IdleAction{s: s}.Run(context.Background())
	if len(keep) != 1 || !keep["unused"] {
		t.Fatal(keep)
	}
	// 無操作の通知だけでは履歴を消さない。
	if records := s.history.Snapshot(); len(records) != 2 {
		t.Fatal(records)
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

// 画面に出すかどうかは Role ではなく UserAlreadyKnows で決める。
func TestOnlyRecordsUserDoesNotKnowAreSentToScreen(t *testing.T) {
	s := testStage(t)
	for _, input := range []types.ConversationInput{
		{Record: types.ConversationRecord{ID: "user", Role: types.RoleUser, Text: "こんにちは"}, UserAlreadyKnows: true},
		{Record: types.ConversationRecord{ID: "agent", Role: types.RoleAgent, Text: "はい"}, UserAlreadyKnows: true},
		{Record: types.ConversationRecord{ID: "interrupted", Role: types.RoleSystem, Text: "遮られた"}, UserAlreadyKnows: true},
		{Record: types.ConversationRecord{ID: "tool", Role: types.RoleTool, Source: "set_whiteboard", CallID: "c1"}},
	} {
		input.ModelAlreadyKnows = true
		s.handle(context.Background(), types.EventConversationInput{ConversationInput: input})
	}
	var sent []string
	for len(s.node.Downstream) > 0 {
		if e, ok := (<-s.node.Downstream).(types.EventConversationRecordAdded); ok {
			sent = append(sent, e.ConversationRecord.ID)
		}
	}
	if strings.Join(sent, ",") != "tool" {
		t.Fatal(sent)
	}
	if len(s.history.Snapshot()) != 4 {
		t.Fatal("会話の記録も保存する必要があります", s.history.Snapshot())
	}
}
