package realtime

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/decision"
	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// 発話の区切りに続いて次の区間が始まり、先の区間の文字起こしが後から返る。
func TestOverlappingTranscriptionsPreserveSpokenOrder(t *testing.T) {
	r := newRig(t)
	parts := []string{"1、2、3", "4、5、6", "7、8、9", "10、11、12", "13、14、15、16", "17、18、19、20", "21、22、23、24", "25、26、27、28", "29、30"}
	id := func(i int) string { return fmt.Sprintf("count-%d", i) }
	complete := func(i int) {
		r.send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": id(i), "transcript": parts[i]})
	}
	for i := range parts {
		r.utterance(id(i))
		if i >= 2 {
			complete(i - 2)
		}
	}
	complete(len(parts) - 1)
	complete(len(parts) - 2)
	complete(len(parts) - 2) // 遅れた区間の重複通知
	got := r.waitVoiceInput()
	want := strings.Join(parts, "\n")
	if got.Record.TextRecord().Text != want {
		t.Fatalf("判断後の本文 = %q, want %q", got.Record.TextRecord().Text, want)
	}
	if got.Reply == "" || got.DelegateToBrain {
		t.Fatal("通常の一次応答になっていない", got)
	}
	if input := <-r.decisionInputs; !strings.Contains(input, strings.ReplaceAll(want, "\n", `\n`)) {
		t.Fatal("判断に全文が渡っていない", input)
	}
	r.waitRecord(got.Record.ID)
	r.utterance("next")
	r.voiceReply("", "次の発話", "", nil)
	next := r.waitVoiceInput()
	if next.Record.TextRecord().Text != "次の発話" {
		t.Fatal("配送済みの文字起こしを持ち越した", next)
	}
	r.waitRecord(next.Record.ID)
	var texts []string
	for _, row := range r.records() {
		if row.Role == types.RoleUser {
			texts = append(texts, row.TextRecord().Text)
		}
	}
	if len(texts) != 2 || texts[0] != want || texts[1] != "次の発話" {
		t.Fatalf("保存した発話 = %q", texts)
	}
}

// 先の区間の失敗や未着があっても、後半だけでユーザーの指示を実行しない。
func TestIncompleteEarlierPartFailsOnceAndDoesNotBlockNextTurn(t *testing.T) {
	for _, tc := range []string{"failed", "timeout"} {
		t.Run(tc, func(t *testing.T) {
			s := newTestStage(t)
			s.cfg.RotateAfter = time.Hour
			startVoice(t, s, "first")
			startVoice(t, s, "last")
			serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "last", "transcript": "実行して"})
			if tc == "failed" {
				serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.failed", "item_id": "first"})
			} else {
				s.voice.parts[0].requestedAt = time.Now().Add(-11 * time.Second)
				s.tick(t.Context(), time.Now())
			}
			if !s.voice.done {
				t.Fatal("未完成の発話を打ち切っていない")
			}
			serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "first", "transcript": "取り消して"})
			if len(s.response.Downstream) != 1 {
				t.Fatalf("エラー記録の件数=%d", len(s.response.Downstream))
			}
			e := (<-s.response.Downstream).(types.EventConversationInput)
			if !strings.Contains(e.ConversationInput.Error, "実行して") {
				t.Fatal("認識できた後半がエラー記録に残っていない", e)
			}
			startVoice(t, s, "next")
			if len(s.voice.parts) != 1 || s.voice.latest().itemID != "next" || s.voice.done {
				t.Fatal("失敗した区間を次の発話へ持ち越した")
			}
		})
	}
}

func TestContinuationWhileDecisionInFlight(t *testing.T) {
	// 先の区間だけで始めた判断があとから返っても、その返答・操作は実行しない。
	firstRequest := make(chan struct{})
	release := make(chan struct{})
	var count atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 1 {
			close(firstRequest)
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		fmt.Fprint(w, `{"answers":[{"name":"turn","type":"choice","choice":"delegate__check_request"}]}`)
	}))
	defer api.Close()
	defer close(release)
	s := newTestStage(t)
	s.queue = eventqueue.New[incoming](nil)
	s.cfg.Decision = decision.Client{APIKey: "test", Endpoint: api.URL}
	complete := func(id, text string) {
		startVoice(t, s, id)
		serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": id, "transcript": text})
	}
	complete("first", "照明を消して、")
	select {
	case <-firstRequest:
	case <-time.After(time.Second):
		t.Fatal("最初の判断を開始していない")
	}
	complete("last", "ではなく、明るくして")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	for range 2 {
		in, ok := s.queue.Pop(ctx)
		if !ok {
			t.Fatal("判断が完了しなかった")
		}
		s.decisionFinished(ctx, in.event.(decisionDone))
	}
	var delivered []string
	for len(s.input.Downstream) > 0 {
		if d, ok := (<-s.input.Downstream).(types.EventVoiceDecision); ok {
			if !d.DelegateToBrain {
				t.Fatal("委譲判断が消えた")
			}
			delivered = append(delivered, d.Record.TextRecord().Text)
		}
	}
	if len(delivered) != 1 || delivered[0] != "照明を消して、\nではなく、明るくして" {
		t.Fatalf("委譲の対象=%q", delivered)
	}
}

// 確定通知は別区間の発話開始より後から届いても、元の item_id に対応する。
func TestLateCommitPreservesEarlierPart(t *testing.T) {
	r := newRig(t)
	send := func(kind, id, transcript string) {
		r.send(map[string]any{"type": kind, "item_id": id, "transcript": transcript})
	}
	send("input_audio_buffer.speech_started", "first", "")
	send("input_audio_buffer.speech_stopped", "first", "")
	send("input_audio_buffer.speech_started", "last", "")
	send("input_audio_buffer.committed", "first", "")
	send("conversation.item.input_audio_transcription.completed", "first", "1、2、3")
	send("input_audio_buffer.speech_stopped", "last", "")
	send("input_audio_buffer.committed", "last", "")
	send("conversation.item.input_audio_transcription.completed", "last", "4、5、6")
	got := r.waitVoiceInput()
	if got.Record.TextRecord().Text != "1、2、3\n4、5、6" {
		t.Fatal("確定通知が遅れた先頭の文字起こしが欠落した", got)
	}
	r.waitRecord(got.Record.ID)
}

// 先行区間が時間切れになっても発話中の後半を捨てず、判断せずに記録する。
func TestEarlierTimeoutDuringLaterSpeechPreservesRecognizedText(t *testing.T) {
	s := newTestStage(t)
	startVoice(t, s, "first")
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_started", "item_id": "last"})
	s.voice.parts[0].requestedAt = time.Now().Add(-11 * time.Second)
	s.tick(t.Context(), time.Now())
	if s.voice.done || !s.speaking || len(s.response.Downstream) != 0 {
		t.Fatal("後続の発話中に全体を終了した")
	}
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_stopped", "item_id": "last"})
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.committed", "item_id": "last"})
	serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "last", "transcript": "やはり取り消して"})
	if !s.voice.done || len(s.response.Downstream) != 1 {
		t.Fatal("後半の確定後にエラーを記録しなかった")
	}
	e := (<-s.response.Downstream).(types.EventConversationInput)
	if !strings.Contains(e.ConversationInput.Error, "やはり取り消して") || !strings.Contains(e.ConversationInput.Error, "時間内") {
		t.Fatal("失敗区間と認識できた本文が含まれていない", e)
	}
	startVoice(t, s, "next")
	if len(s.voice.parts) != 1 || s.voice.latest().itemID != "next" {
		t.Fatal("不完全な発話を次の指示に混ぜた")
	}
}
