package wschat

import (
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/display"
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

// 履歴は世代を持たず、表示中の発話は同じ WebSocket の別メッセージで世代を伝える。
func TestLiveUtteranceCarriesGenerationWithoutHistory(t *testing.T) {
	msg, _, ok := messageForEvent(types.EventConversationRecordAdded{ConversationInput: types.ConversationInput{ID: "1/user1", Role: types.RoleUser, Record: types.ConversationRecord{Text: "おはよう"}}})
	if !ok {
		t.Fatal("messageForEvent returned ok=false")
	}
	records := msg["records"].([]map[string]any)
	if msg["type"] != "conversation_records" || len(records) != 1 || records[0]["generation_id"] != nil || records[0]["role"] != types.RoleUser {
		t.Fatal(msg)
	}
	live, _, ok := messageForEvent(types.EventVoiceDecision{Record: types.ConversationInput{Record: types.ConversationRecord{Text: "おはよう"}}, GenerationID: 3})
	if !ok || live["type"] != "user_utterance" || live["generation_id"] != types.GenerationID(3) || live["text"] != "おはよう" {
		t.Fatal(live)
	}
}

func TestRecordedFlagsAreSentInWebSocketMessage(t *testing.T) {
	msg, _, ok := messageForEvent(types.EventConversationRecordAdded{ConversationInput: types.ConversationInput{
		ID: "known", Role: types.RoleAgent, Record: types.ConversationRecord{Text: "返答"},
		ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, UserAlreadyKnows: true, RetainTitleOnly: true},
	}})
	if !ok {
		t.Fatal("既知の記録を送っていません")
	}
	record := msg["records"].([]map[string]any)[0]
	if record["model_already_knows"] != true || record["model_should_respond"] != false ||
		record["user_already_knows"] != true || record["subscribable"] != false ||
		record["realtime_context"] != false || record["retain_title_only"] != true || record["text"] != "返答" {
		t.Fatal(record)
	}
}

func TestPlaybackAcknowledgementUsesOneCurrentBoundClient(t *testing.T) {
	displays := display.NewStore()
	displays.Join("peer", "音声端末")
	displays.Join("other", "別端末")
	if err := displays.Select("音声端末"); err != nil {
		t.Fatal(err)
	}
	_, rev := displays.ActiveSelection()
	c := &chatWS{displays: displays, playback: pendingPlayback{
		marker: types.EventPlaybackMarker{PlaybackPoint: types.PlaybackPoint{PeerID: "peer", SelectionRevision: rev}, ReplyID: "reply", GenerationID: 2},
		id:     "once", until: time.Now().Add(time.Second),
	}}
	if _, ok := c.acknowledgePlayback("other", "once"); ok {
		t.Fatal("別端末の確認が通った")
	}
	if _, ok := c.acknowledgePlayback("peer", "old"); ok {
		t.Fatal("昔の確認が通った")
	}
	if ack, ok := c.acknowledgePlayback("peer", "once"); !ok || ack.ReplyID != "reply" || ack.GenerationID != 2 {
		t.Fatal(ack, ok)
	}
	if _, ok := c.acknowledgePlayback("peer", "once"); ok {
		t.Fatal("重複確認が通った")
	}
}
