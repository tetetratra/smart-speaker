package conversationflow

import (
	"context"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func testStage() *stage {
	gen := generation.NewStore()
	gen.Next()
	return &stage{deliveries: make(map[string]types.EventConversationDelivery), brainDecisions: make(map[string]types.EventBrainDecision), cfg: Config{Generation: gen, Pause: playbackpause.NewStore()}, node: &graph.Stage{Downstream: make(chan types.Event, 20)}}
}

func (s *stage) next(t *testing.T) types.Event {
	t.Helper()
	select {
	case e := <-s.node.Downstream:
		return e
	default:
		t.Fatal("イベントが出ていません")
		return nil
	}
}

func (s *stage) none(t *testing.T) {
	t.Helper()
	select {
	case e := <-s.node.Downstream:
		t.Fatal("不要なイベントです", e)
	default:
	}
}

func TestHistoryOnlyReminderDoesNotRequestResponse(t *testing.T) {
	s := testStage()
	input := types.ConversationInput{Role: types.RoleSystem, Source: "remind", Record: types.ConversationRecord{Text: "履歴のみ"}}
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: input})
	s.none(t)
}

// resumed は、一時停止が解けているかを、一時停止の hook を付けたステージで音声フレームを受け取れるかで確かめる。
func resumed(pause *playbackpause.Store) bool {
	st := &graph.Stage{Upstream: make(chan types.Event, 1)}
	playbackpause.AttachHold(st, pause)
	st.Upstream <- types.EventAudioFrame{}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, ok := st.Receive(ctx)
	return ok
}

func spokenInput(ctx context.Context, id, text, reply string, gen types.GenerationID, delegate bool) types.EventVoiceDecision {
	return types.EventVoiceDecision{
		GenerationID: gen, Record: types.ConversationInput{ID: id, Role: types.RoleUser, Source: types.RealtimeSource, Record: types.ConversationRecord{Text: text}, ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, RealtimeContext: true}},
		Reply: reply, DelegateToBrain: delegate, Context: ctx,
	}
}

// recordVoice は、記録係に渡したイベントがそのまま戻ってくるところまで進める。
func (s *stage) recordVoice(t *testing.T, ctx context.Context, input types.EventVoiceDecision) {
	t.Helper()
	s.handle(ctx, input)
	record, ok := s.next(t).(types.EventConversationInput)
	if !ok || record.ConversationInput.ID != input.Record.ID || record.ConversationInput.TextRecord().Text != input.Record.TextRecord().Text || !record.ModelAlreadyKnows || !record.RealtimeContext || record.ModelShouldRespond {
		t.Fatal(record)
	}
	s.none(t)
	s.handle(ctx, record)
}

func TestVoiceDecisionWaitsForOwnRecord(t *testing.T) {
	s := testStage()
	ctx := t.Context()
	result := spokenInput(ctx, "u", "明日の予定は？", "確認するね。", s.cfg.Generation.Current(), true)
	s.handle(ctx, result)
	record := s.next(t).(types.EventConversationInput)
	s.none(t)

	other := record
	other.ConversationInput.ID = "other"
	s.handle(ctx, other)
	s.none(t)

	s.handle(ctx, record)
	s.takeVoiceResponse(t)
	if got := s.next(t).(types.EventResponseRequest); got.Text != result.Reply {
		t.Fatal(got)
	}
	if got := s.next(t).(types.EventBrainRequest); got.Input == nil || got.Input.ID != result.Record.ID {
		t.Fatal(got)
	}
	s.handle(ctx, record)
	s.none(t)
}

func TestVoiceDecisionCanceledWhileWaitingForRecord(t *testing.T) {
	s := testStage()
	ctx := t.Context()
	voice, cancel := context.WithCancel(ctx)
	result := spokenInput(voice, "u", "古い依頼", "確認するね。", s.cfg.Generation.Current(), true)
	s.handle(ctx, result)
	record := s.next(t).(types.EventConversationInput)
	cancel()

	s.handle(ctx, record)
	s.settledVoice(t, "u")
	s.none(t)
	if len(s.voiceDecisions) != 0 || s.cfg.Generation.Current() != result.GenerationID {
		t.Fatal("取り消された発話のために世代を進めたか、判定を保持した")
	}
}

func (s *stage) takeVoiceResponse(t *testing.T) types.GenerationID {
	t.Helper()
	gen := s.next(t).(types.EventGenerationChanged).GenerationID
	if gen != s.cfg.Generation.Current() {
		t.Fatal(gen)
	}
	if _, ok := s.next(t).(types.EventConversationActive); !ok {
		t.Fatal("会話の時計への通知がない")
	}
	return gen
}

func (s *stage) settledVoice(t *testing.T, id string) {
	t.Helper()
	if got, ok := s.next(t).(types.EventVoiceTurnSettled); !ok || got.RecordID != id {
		t.Fatal(got)
	}
}

func TestVoiceRespondsWithoutBrain(t *testing.T) {
	s := testStage()
	input := spokenInput(t.Context(), "u", "うん", "そうだったんだ。", s.cfg.Generation.Current(), false)
	s.cfg.Pause.SpeechStarted()
	s.cfg.Pause.SpeechStopped(time.Hour)
	s.recordVoice(t, t.Context(), input)
	gen := s.takeVoiceResponse(t)
	if req := s.next(t).(types.EventResponseRequest); req.Text != "そうだったんだ。" || req.ResponseAuthor != types.ResponseAuthorRealtime || req.GenerationID != gen || !resumed(s.cfg.Pause) {
		t.Fatal(req)
	}
	s.settledVoice(t, "u")
	s.none(t)
}

func TestVoiceDelegatesOnceAfterQueuingOptionalReply(t *testing.T) {
	for _, first := range []string{"確認するね。", ""} {
		t.Run(first, func(t *testing.T) {
			s := testStage()
			ctx := t.Context()
			input := spokenInput(ctx, "u", "明日の予定は？", first, s.cfg.Generation.Current(), true)
			input.Tier = types.BrainTierLow
			s.recordVoice(t, ctx, input)
			gen := s.takeVoiceResponse(t)
			if first != "" {
				if req := s.next(t).(types.EventResponseRequest); req.Text != first || req.GenerationID != gen {
					t.Fatal(req)
				}
			}
			request := s.next(t).(types.EventBrainRequest)
			if request.Tier != types.BrainTierLow || request.Input == nil || request.Input.ID != input.Record.ID || request.Input.TextRecord().Text != input.Record.TextRecord().Text || request.RealtimeHandoff == nil || request.RealtimeHandoff.SpokenReply != first {
				t.Fatal(request)
			}
			s.none(t)
			s.brainSaid(ctx, types.EventBrainDecision{RequestID: request.RequestID, GenerationID: gen, Reference: "場所は未定。", Record: types.ConversationInput{ID: "answer",
				Record: types.ConversationRecord{Text: "会議が1件あります。"},
			}})
			got := s.next(t).(types.EventResponseRequest)
			if got.Text != "会議が1件あります。" || got.Reference != "場所は未定。" || got.ResponseAuthor != types.ResponseAuthorBrain || got.GenerationID != gen {
				t.Fatal(got)
			}
			s.settledVoice(t, "u")
			s.none(t)
		})
	}
}

func TestBackchannelAndCanceledVoiceDoNotInterruptBrain(t *testing.T) {
	s := testStage()
	ctx := t.Context()
	s.recordVoice(t, ctx, spokenInput(ctx, "u", "明日の天気は？", "", s.cfg.Generation.Current(), true))
	gen := s.takeVoiceResponse(t)
	req := s.next(t).(types.EventBrainRequest)

	s.cfg.Pause.SpeechStarted()
	s.cfg.Pause.SpeechStopped(time.Hour)
	s.recordVoice(t, ctx, spokenInput(ctx, "backchannel", "うん", "", gen, false))
	if !resumed(s.cfg.Pause) {
		t.Fatal("相槌のあとは読み上げを再開する")
	}
	stale, cancel := context.WithCancel(ctx)
	cancel()
	s.recordVoice(t, ctx, spokenInput(stale, "old", "別の検索", "調べます", gen, true))
	s.settledVoice(t, "old")
	s.none(t)
	s.brainSaid(ctx, types.EventBrainDecision{RequestID: req.RequestID, GenerationID: gen, Record: types.ConversationInput{Record: types.ConversationRecord{Text: "晴れです。"}}})
	if got := s.next(t).(types.EventResponseRequest); got.Text != "晴れです。" || got.GenerationID != gen {
		t.Fatal(got)
	}
	s.settledVoice(t, "u")
}

func TestBrainNoReplyEndsOnlyMatchingTurnWithoutSpeaking(t *testing.T) {
	s := testStage()
	ctx := t.Context()
	s.recordVoice(t, ctx, spokenInput(ctx, "u", "返答しないで", "", s.cfg.Generation.Current(), true))
	gen := s.takeVoiceResponse(t)
	req := s.next(t).(types.EventBrainRequest)
	s.brainSaid(ctx, types.EventBrainDecision{RequestID: "other", Record: types.ConversationInput{Recipient: "別の相手", Record: types.ConversationRecord{}}})
	if s.turn == nil {
		t.Fatal("別の応答でユーザーの返答待ちを終了した")
	}
	s.brainSaid(ctx, types.EventBrainDecision{RequestID: req.RequestID, NoReply: true, GenerationID: gen, Record: types.ConversationInput{Record: types.ConversationRecord{}}})
	s.settledVoice(t, "u")
	s.none(t)
	if s.turn != nil {
		t.Fatal("無応答のため、返答待ちは終了する必要がある")
	}
}

func TestOutOfTurnWakeIsRetainedWhileBrainIsThinking(t *testing.T) {
	s := testStage()
	ctx := t.Context()
	s.recordVoice(t, ctx, spokenInput(ctx, "u", "明日の予定は？", "", s.cfg.Generation.Current(), true))
	gen := s.takeVoiceResponse(t)
	req := s.next(t).(types.EventBrainRequest)
	for _, source := range []string{"remind", types.TextInputSource, "claude_code", "custom_event"} {
		s.record(ctx,
			types.ConversationInput{Role: types.RoleSystem, Source: source, Record: types.ConversationRecord{Text: "知らせて"}, ConversationFlags: types.ConversationFlags{ModelShouldRespond: true}}, "")
		external := s.next(t).(types.EventBrainRequest)
		if external.Wake != (source == "remind" || source == types.TextInputSource) {
			t.Fatal(external)
		}
		s.brainSaid(ctx, types.EventBrainDecision{RequestID: external.RequestID, Wake: external.Wake, Record: types.ConversationInput{Record: types.ConversationRecord{Text: source}}})
		s.none(t)
	}
	s.brainSaid(ctx, types.EventBrainDecision{RequestID: req.RequestID, NoReply: true, GenerationID: gen, Record: types.ConversationInput{Record: types.ConversationRecord{}}})
	s.settledVoice(t, "u")
	for _, source := range []string{"remind", types.TextInputSource, "claude_code", "custom_event"} {
		got := s.next(t).(types.EventResponseRequest)
		if got.Text != source || !got.NewGeneration || got.Wake != (source == "remind" || source == types.TextInputSource) {
			t.Fatal(got)
		}
	}
	s.none(t)
}

func TestAnswerOfInterruptedBrainTurnIsDropped(t *testing.T) {
	s := testStage()
	ctx := t.Context()
	s.recordVoice(t, ctx, spokenInput(ctx, "first", "一つ目の情報は？", "", s.cfg.Generation.Current(), true))
	gen := s.takeVoiceResponse(t)
	req := s.next(t).(types.EventBrainRequest)
	s.recordVoice(t, ctx, spokenInput(ctx, "second", "ありがとう", "どういたしまして。", gen, false))
	s.takeVoiceResponse(t)
	s.next(t)
	s.settledVoice(t, "second")
	s.brainSaid(ctx, types.EventBrainDecision{RequestID: req.RequestID, GenerationID: gen, Record: types.ConversationInput{Record: types.ConversationRecord{Text: "古い答え"}}})
	s.none(t)
}

func TestInterimReplyDoesNotSettleVoiceOrConsumeSilenceExpectation(t *testing.T) {
	s := testStage()
	ctx := t.Context()
	s.recordVoice(t, ctx, spokenInput(ctx, "u", "長い調査して", "", s.cfg.Generation.Current(), true))
	gen := s.takeVoiceResponse(t)
	req := s.next(t).(types.EventBrainRequest)
	s.silence.expected = req.RequestID
	interim := types.EventBrainDecision{RequestID: req.RequestID, GenerationID: gen, Interim: true, Record: types.ConversationInput{ID: "progress", Record: types.ConversationRecord{Text: "確認中だよ。"}}}
	s.brainSaid(ctx, interim)
	got := s.next(t).(types.EventResponseRequest)
	if got.Text != "確認中だよ。" || got.GenerationID != gen || got.PlaybackReplyID != "" || s.turn == nil || s.silence.expected != req.RequestID {
		t.Fatal(got, s.turn, s.silence)
	}
	s.none(t)
	s.brainSaid(ctx, types.EventBrainDecision{RequestID: req.RequestID, GenerationID: gen, Record: types.ConversationInput{ID: "final", Record: types.ConversationRecord{Text: "調査完了。"}}})
	got = s.next(t).(types.EventResponseRequest)
	if got.Text != "調査完了。" || got.GenerationID != gen {
		t.Fatal(got)
	}
	s.settledVoice(t, "u")
	s.none(t)
	if s.turn != nil || s.silence.expected != "" {
		t.Fatal(s.turn, s.silence)
	}
	// 元の世代の途中返答は割り込み後に話さない。
	s.brainSaid(ctx, interim)
	s.none(t)
}

func TestDeliveryTierReachesBrain(t *testing.T) {
	for _, tier := range []types.BrainTier{"", types.BrainTierLow, types.BrainTierMedium, types.BrainTierHigh} {
		s := testStage()
		ctx := t.Context()
		input := types.ConversationInput{ID: "reminder", Role: types.RoleSystem, Source: "remind", Record: types.ConversationRecord{Text: "fixture"}, ConversationFlags: types.ConversationFlags{ModelShouldRespond: true}}
		s.handle(ctx, types.EventConversationDelivery{ConversationInput: input, Tier: tier})
		record := s.next(t).(types.EventConversationInput)
		if record.Tier != tier {
			t.Fatal(record)
		}
		s.handle(ctx, record)
		request := s.next(t).(types.EventBrainRequest)
		if request.Tier != tier {
			t.Fatal(request)
		}
	}
}
