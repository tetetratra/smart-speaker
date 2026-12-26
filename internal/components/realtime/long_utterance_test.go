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

// 失敗した区間の位置や通知順に関わらず、正常な本文を発話順で判断・保存する。
func TestFailedTranscriptionPartsAreSkipped(t *testing.T) {
	for _, failed := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("failed-%d", failed), func(t *testing.T) {
			r := newRig(t)
			parts := []string{"先頭", "中間", "末尾"}
			id := func(i int) string { return fmt.Sprintf("part-%d", i) }
			for i := range parts {
				r.utterance(id(i))
			}
			for _, i := range []int{2, 0, 1} {
				if i == failed {
					r.send(map[string]any{"type": "conversation.item.input_audio_transcription.failed", "item_id": id(i), "error": map[string]string{"code": "credit_balance_exhausted", "message": "fixture"}})
					// 失敗確定後の遅延した通知は採用しない。
					r.send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": id(i), "transcript": "失敗区間"})
				} else {
					r.send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": id(i), "transcript": parts[i]})
				}
			}
			var successful []string
			for i, part := range parts {
				if i != failed {
					successful = append(successful, part)
				}
			}
			want := strings.Join(successful, "\n")
			got := r.waitVoiceInput()
			if got.Record.TextRecord().Text != want {
				t.Fatalf("判断後の本文 = %q, want %q", got.Record.TextRecord().Text, want)
			}
			if input := <-r.decisionInputs; !strings.Contains(input, strings.ReplaceAll(want, "\n", `\n`)) || strings.Contains(input, "credit_balance_exhausted") || strings.Contains(input, "失敗区間") {
				t.Fatal("成功した本文だけが判断に渡っていない", input)
			}
			r.waitRecord(got.Record.ID)
			r.utterance("next")
			r.voiceReply("", "次の発話", "", nil)
			next := r.waitVoiceInput()
			if next.Record.TextRecord().Text != "次の発話" {
				t.Fatal("配送済みの本文を持ち越した", next)
			}
			r.waitRecord(next.Record.ID)
			var texts []string
			for _, row := range r.records() {
				if row.Role == types.RoleUser {
					texts = append(texts, row.TextRecord().Text)
				}
				if row.Error != "" {
					t.Fatal("部分失敗で全体のエラーを保存した", row)
				}
			}
			if len(texts) != 2 || texts[0] != want || texts[1] != "次の発話" {
				t.Fatalf("保存した発話 = %q", texts)
			}
		})
	}
}

func TestAllTranscriptionPartsFailedDoesNotCallDecision(t *testing.T) {
	s := newTestStage(t)
	startVoice(t, s, "first")
	startVoice(t, s, "last")
	serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.failed", "item_id": "first", "error": map[string]string{"code": "credit_balance_exhausted", "message": "fixture"}})
	serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.failed", "item_id": "last"})
	if !s.voice.done || s.voice.deciding || len(s.response.Downstream) != 1 {
		t.Fatal("全失敗で判断を始めたか、エラーを記録しなかった")
	}
	e := (<-s.response.Downstream).(types.EventConversationInput)
	if !strings.Contains(e.ConversationInput.Error, "credit_balance_exhausted") {
		t.Fatal("APIの失敗理由を保存していない", e)
	}
	startVoice(t, s, "next")
	if len(s.voice.parts) != 1 || s.voice.latest().itemID != "next" {
		t.Fatal("失敗区間を持ち越した")
	}
}

func TestContinuationWhileDecisionInFlight(t *testing.T) {
	for _, blockCall := range []int32{1, 2} {
		t.Run(fmt.Sprint(blockCall), func(t *testing.T) { checkContinuationWhileDecisionInFlight(t, blockCall) })
	}
}

func checkContinuationWhileDecisionInFlight(t *testing.T, blockCall int32) {
	// 先の区間だけで始めた判断があとから返っても、その返答・操作は実行しない。
	firstRequest := make(chan struct{})
	release := make(chan struct{})
	var count atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == blockCall {
			close(firstRequest)
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		delegateDecision(w, r)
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

// 先行区間の時間切れ中に後続の発話をしていても、後続の本文が届くまで待って判断する。
func TestEarlierTimeoutDuringLaterSpeechPreservesRecognizedText(t *testing.T) {
	s := newTestStage(t)
	s.queue = eventqueue.New[incoming](nil)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		delegateDecision(w, r)
	}))
	defer api.Close()
	s.cfg.Decision = decision.Client{APIKey: "test", Endpoint: api.URL}
	startVoice(t, s, "first")
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_started", "item_id": "last"})
	s.voice.parts[0].requestedAt = time.Now().Add(-11 * time.Second)
	s.tick(t.Context(), time.Now())
	if s.voice.done || s.voice.deciding || !s.speaking || len(s.response.Downstream) != 0 {
		t.Fatal("後続の発話中に全体を終了した")
	}
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_stopped", "item_id": "last"})
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.committed", "item_id": "last"})
	serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "last", "transcript": "やはり取り消して"})
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	in, ok := s.queue.Pop(ctx)
	if !ok {
		t.Fatal("正常な後半の判断を開始していない")
	}
	s.decisionFinished(ctx, in.event.(decisionDone))
	if !s.voice.done || len(s.response.Downstream) != 0 {
		t.Fatal("部分失敗で全体をエラー扱いした")
	}
	var result []types.EventVoiceDecision
	for len(s.input.Downstream) > 0 {
		if d, ok := (<-s.input.Downstream).(types.EventVoiceDecision); ok {
			result = append(result, d)
		}
	}
	if len(result) != 1 || result[0].Record.TextRecord().Text != "やはり取り消して" || !result[0].DelegateToBrain {
		t.Fatalf("判断に渡した発話=%v", result)
	}
	startVoice(t, s, "next")
	if len(s.voice.parts) != 1 || s.voice.latest().itemID != "next" {
		t.Fatal("配送済みの発話を次に混ぜた")
	}
}

// 最後の区間のcommitが届かない場合でも、成功した先行区間に判断・履歴を対応付ける。
func TestLastUncommittedTimeoutUsesSuccessfulPart(t *testing.T) {
	s := newTestStage(t)
	s.queue = eventqueue.New[incoming](nil)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		delegateDecision(w, r)
	}))
	defer api.Close()
	s.cfg.Decision = decision.Client{APIKey: "test", Endpoint: api.URL}
	startVoice(t, s, "first")
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_started", "item_id": "last"})
	serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "first", "transcript": "明日の予定を教えて"})
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_stopped", "item_id": "last"})
	s.voice.latest().stoppedAt = time.Now().Add(-11 * time.Second)
	s.tick(t.Context(), time.Now())
	if part := s.voice.decisionPart(); part.itemID != "first" || part.requestedAt.IsZero() {
		t.Fatal("認識に成功した区間と対応付いていない", part)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	in, ok := s.queue.Pop(ctx)
	if !ok {
		t.Fatal("先行区間の判断を開始していない")
	}
	s.decisionFinished(ctx, in.event.(decisionDone))
	for len(s.input.Downstream) > 0 {
		if d, ok := (<-s.input.Downstream).(types.EventVoiceDecision); ok {
			if d.Record.ID != s.recordID("first") || d.Record.TextRecord().Text != "明日の予定を教えて" {
				t.Fatal("履歴と本文が成功区間と対応していない", d)
			}
			return
		}
	}
	t.Fatal("判断が配送されていない")
}
