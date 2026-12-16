package realtime

import (
	"context"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// 直接読む本文も、読み上げの終了を待って採番し、補足だけを別の会話項目へ入れる。
func TestOutOfTurnTextWaitsAndSeparatesReference(t *testing.T) {
	s := newTestStage(t)
	gen := s.cfg.Generation.Current()
	s.items["playing"] = &assistantItem{generation: gen, generated: "前の回答。"}
	s.pendingOutput["playing"] = true
	s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{NewGeneration: true, Text: "画像は読めるよ。", Reference: "画像の下部は途切れている。"}})
	noCommand(t, s)
	s.sent(context.Background(), types.AudioFrame{ItemID: "playing", End: true})
	s.maybeRespond(context.Background())
	if s.cfg.Generation.Current() != gen+1 {
		t.Fatal("新しい世代を採番していません")
	}
	ref := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
	if ref["role"] != "assistant" || !strings.Contains(ref["content"].([]any)[0].(map[string]any)["text"].(string), "画像の下部") {
		t.Fatal(ref)
	}
	// 直接話す応答が続いても、補足を次のセッションへ再送しない。
	if len(s.externalRecords) != 0 || len(s.externalPending) != 0 || len(s.externalOrder) != 0 {
		t.Fatal("補足が外部記録の再送キューに入りました")
	}
	item := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
	if item["role"] != "assistant" || item["content"].([]any)[0].(map[string]any)["text"] != "画像は読めるよ。" {
		t.Fatal(item)
	}
	changed := (<-s.transcription.Downstream).(types.EventGenerationChanged)
	text := (<-s.response.Downstream).(types.EventResponseText)
	done := (<-s.response.Downstream).(types.EventResponseText)
	if changed.GenerationID != gen+1 || text.GenerationID != gen+1 || text.Text != "画像は読めるよ。" || !done.Done {
		t.Fatal(changed, text, done)
	}
	noCommand(t, s)
}

// 世代が古くなった回答は、本文だけでなく補足も会話に追加しない。
func TestStaleTextDoesNotLeakReference(t *testing.T) {
	s := newTestStage(t)
	gen := s.cfg.Generation.Current()
	s.active = "existing"
	s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{GenerationID: gen, Text: "古い本文", Reference: "古い補足"}})
	s.cfg.Generation.Next()
	s.active = ""
	s.maybeRespond(context.Background())
	noCommand(t, s)
	if len(s.externalRecords) > 0 || len(s.pendingRequests) > 0 {
		t.Fatal(s.externalRecords, s.pendingRequests)
	}
}

// 候補は分類結果を待たずに作るため、世代が同じ間も直前の欠片の完了位置を知らせる。
func TestCandidatesReceiveUnreadChunkBeforeGenerationChanges(t *testing.T) {
	s := newTestStage(t)
	gen := s.cfg.Generation.Current()
	s.items["a"] = &assistantItem{generation: gen, generated: "最初の文。\n 次の文の途中。最後の文。", sent: "最初の文。"}
	s.itemOrder = []string{"a"}
	s.pendingOutput["a"] = true
	// 次の欠片は途中まで音声を送っても、Finalになるまでは完了扱いにしない。
	s.sent(context.Background(), types.AudioFrame{ItemID: "a", GenerationID: gen, Text: "次の文の途中。", Final: false})
	s.makeCandidates(context.Background(), types.ResponseCandidatesRequest{UtteranceID: "u", GenerationID: gen, Candidates: []types.ResponseCandidate{{Kind: types.CandidateRespond}}})
	response, notice := popResponse(t, s)
	if response["conversation"] != "none" || !strings.Contains(notice, "送り終えた欠片: 最初の文。") || !strings.Contains(notice, "未読本文（途中で止めた欠片の先頭から）: 次の文の途中。最後の文。") {
		t.Fatal(response, notice)
	}
	if s.cfg.Generation.Current() != gen {
		t.Fatal("候補生成で世代を進めました")
	}
}

// 質問へ切り替えて元のassistant項目を修復しても、後の『続けて』に必要な未読本文は会話へ残す。
func TestRepairPreservesUnreadTextForLaterContinuation(t *testing.T) {
	s := newTestStage(t)
	gen := s.cfg.Generation.Current()
	s.items["a"] = &assistantItem{generation: gen, generated: "最初の文。\n 次の 文。最後の文。", sent: "最初の文。"}
	s.itemOrder = []string{"a"}
	s.pendingOutput["a"] = true
	s.cfg.Generation.Next()
	if !s.repairInterrupted() {
		t.Fatal("修復していません")
	}
	ctx := context.Background()
	command, ok := s.transport.commands.Pop(ctx)
	if !ok || !isNotice(command.(map[string]any)) {
		t.Fatal(command)
	}
	notice := noticeText(command.(map[string]any))
	if !strings.Contains(notice, "未読本文（途中で止めた欠片の先頭から）: 次の 文。最後の文。") {
		t.Fatal(notice)
	}
	deleted := popCommand(t, s, "conversation.item.delete")
	if deleted["item_id"] != "a" {
		t.Fatal(deleted)
	}
	item := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
	text := item["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.HasPrefix(text, "最初の文。") || strings.Contains(text, "最後の文") {
		t.Fatal("未読本文が発話済み項目に入りました", text)
	}
	if s.items["a"] != nil {
		t.Fatal("古い項目が残っています")
	}
}

func TestUnreadTextKeepsOriginalSpacesAfterCompletedChunks(t *testing.T) {
	cases := []struct{ generated, sent, want string }{
		{" 一文目。\n\t二 文目。続き。", "一文目。二 文目。", "続き。"},
		{"前半。 後 半。", "前半。", "後 半。"},
		{"欠片の途中。次。", "", "欠片の途中。次。"},
		{"完了。\n", "完了。", ""},
	}
	for _, c := range cases {
		if got := unreadText(c.generated, c.sent); got != c.want {
			t.Fatalf("%qの未読部=%q, want=%q", c.generated, got, c.want)
		}
	}
}
