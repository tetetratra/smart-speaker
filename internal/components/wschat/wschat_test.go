package wschat

import (
	"testing"
	"time"

	types "github.com/tetetratra/smart-speaker/internal/types"
)

func TestMessageForEventSpeechStart(t *testing.T) {
	msg, targetID, ok := messageForEvent(types.EventSpeechStart{})

	if !ok {
		t.Fatal("messageForEvent returned ok=false")
	}
	if targetID != "" {
		t.Fatalf("targetID = %q, want empty", targetID)
	}
	if got := msg["type"]; got != "speech_start" {
		t.Fatalf("type = %v, want speech_start", got)
	}
	if len(msg) != 1 {
		t.Fatalf("msg = %v, want only type", msg)
	}
}

func TestMessageForAudioSentIncludesSegmentDuration(t *testing.T) {
	msg, _, ok := messageForEvent(types.EventAudioSent{AudioFrame: types.AudioFrame{GenerationID: 2, SegmentID: "item/1", Text: "こんにちは", SegmentDuration: 1500 * time.Millisecond}})
	if !ok {
		t.Fatal("messageForEvent returned ok=false")
	}
	if got := msg["duration_ms"]; got != int64(1500) {
		t.Fatalf("duration_ms = %v, want 1500", got)
	}
	msg, _, ok = messageForEvent(types.EventAudioSent{AudioFrame: types.AudioFrame{GenerationID: 2, End: true}})
	if !ok {
		t.Fatal("messageForEvent returned ok=false")
	}
	if _, exists := msg["duration_ms"]; exists {
		t.Fatal("区間の長さが不明な通知に duration_ms を含めません")
	}
}

// 画面がチャット欄の発話を応答と組にできるよう、記録には世代を載せる。
func TestMessageForRecordIncludesGeneration(t *testing.T) {
	msg, _, ok := messageForEvent(types.EventConversationRecordAdded{ConversationRecord: types.ConversationRecord{ID: "1/user1", Role: types.RoleUser, Text: "おはよう", GenerationID: 3}})
	if !ok {
		t.Fatal("messageForEvent returned ok=false")
	}
	records := msg["records"].([]map[string]any)
	if msg["type"] != "conversation_records" || len(records) != 1 || records[0]["generation_id"] != uint64(3) || records[0]["role"] != types.RoleUser {
		t.Fatal(msg)
	}
}

func TestKnownRecordStillReachesScreenWithVisibilityFlag(t *testing.T) {
	msg, _, ok := messageForEvent(types.EventConversationRecordAdded{ConversationRecord: types.ConversationRecord{ID: "known", Role: types.RoleAgent, Text: "返答"}, UserAlreadyKnows: true})
	if !ok {
		t.Fatal("既知の記録を送っていません")
	}
	record := msg["records"].([]map[string]any)[0]
	if record["user_already_knows"] != true || record["text"] != "返答" {
		t.Fatal(record)
	}
}
