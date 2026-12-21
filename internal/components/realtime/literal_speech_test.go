package realtime

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// 文章を渡された応答依頼は、応答を作らせずに assistant の item として会話に足し、その ID で読み上げへ流す。
// 読み上げ済みの記録は、ふつうの応答と同じくこの ID で残る。続く応答依頼もそのまま送る。
func TestRequestWithTextSpeaksIt(t *testing.T) {
	s := newTestStage(t)
	gen := s.cfg.Generation.Current()
	s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{GenerationID: gen, ResponseAuthor: types.ResponseAuthorRealtime, Text: "予定をのぞいてみるね"}})
	s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{GenerationID: gen, ResponseAuthor: types.ResponseAuthorBrain, UsageReplyID: "brain/test", Text: "会議が1件あるよ。"}})
	create := popCommand(t, s, "conversation.item.create")
	item := create["item"].(map[string]any)
	id := item["id"].(string)
	if item["role"] != "assistant" || item["content"].([]any)[0].(map[string]any)["text"] != "予定をのぞいてみるね" || !strings.HasPrefix(id, "item_") {
		t.Fatal(create)
	}
	text := (<-s.response.Downstream).(types.EventResponseText)
	done := (<-s.response.Downstream).(types.EventResponseText)
	if text.ItemID != id || text.Text != "予定をのぞいてみるね" || text.GenerationID != gen || !done.Done || done.ItemID != id {
		t.Fatal(text, done)
	}
	// 続く頭脳AIの答えも、生成を挟まず同じ入口で読み上げる。
	answer := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
	if answer["role"] != "assistant" || answer["content"].([]any)[0].(map[string]any)["text"] != "会議が1件あるよ。" {
		t.Fatal(answer)
	}
	answerText := (<-s.response.Downstream).(types.EventResponseText)
	answerDone := (<-s.response.Downstream).(types.EventResponseText)
	if answerText.Text != "会議が1件あるよ。" || answerText.GenerationID != gen || !answerDone.Done {
		t.Fatal(answerText, answerDone)
	}
	noCommand(t, s)
	s.sent(context.Background(), types.AudioFrame{GenerationID: gen, ItemID: id, SegmentID: id + "/0", Final: true, Text: "予定をのぞいてみるね"})
	record := (<-s.response.Downstream).(types.EventConversationInput).ConversationInput
	if record.Title != "会話AI: 予定をのぞいてみるね" || record.Role != types.RoleAgent || record.TextRecord().ResponseAuthor != types.ResponseAuthorRealtime || len(record.Metadata) != 0 || record.TextRecord().Text != "予定をのぞいてみるね" || record.ID != fmt.Sprintf("%d/%s/0", s.epoch, id) {
		t.Fatal(record)
	}
	brainID := answerText.ItemID
	s.sent(context.Background(), types.AudioFrame{GenerationID: gen, ItemID: brainID, SegmentID: brainID + "/0", Final: true, Text: answerText.Text})
	spoken := (<-s.response.Downstream).(types.EventConversationInput).ConversationInput
	if spoken.Title != "頭脳AI: 会議が1件あるよ。" || spoken.TextRecord().ResponseAuthor != types.ResponseAuthorBrain || spoken.Source != types.RealtimeSource || spoken.Metadata[types.BrainReplyIDMetadataKey] != "brain/test" {
		t.Fatal(spoken)
	}

}
