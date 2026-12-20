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
	return &stage{cfg: Config{Generation: gen, Pause: playbackpause.NewStore()}, node: &graph.Stage{Downstream: make(chan types.Event, 20)}}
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
	input := types.ConversationInput{Record: types.ConversationRecord{Role: types.RoleSystem, Source: "remind", Text: "履歴のみ"}}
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

func spokenInput(ctx context.Context, id, text, reply string, gen types.GenerationID, delegate bool) types.ConversationInput {
	return types.ConversationInput{
		Record:            types.ConversationRecord{ID: id, Role: types.RoleUser, Source: types.RealtimeSource, Text: text, GenerationID: gen, Routing: &types.ConversationRouting{RealtimeContext: true, BrainResponse: delegate}},
		ModelAlreadyKnows: true, VoiceReply: &types.VoiceReply{Text: reply, DelegateToBrain: delegate, Context: ctx},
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
	s.record(t.Context(), input)
	gen := s.takeVoiceResponse(t)
	if req := s.next(t).(types.EventResponseRequest); req.Text != "そうだったんだ。" || req.GenerationID != gen || !resumed(s.cfg.Pause) {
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
			s.record(ctx, input)
			gen := s.takeVoiceResponse(t)
			if first != "" {
				if req := s.next(t).(types.EventResponseRequest); req.Text != first || req.GenerationID != gen {
					t.Fatal(req)
				}
			}
			request := s.next(t).(types.EventBrainRequest)
			if request.Input == nil || request.Input.ID != input.Record.ID || request.Input.Text != input.Record.Text || request.RealtimeHandoff == nil || request.RealtimeHandoff.SpokenReply != first {
				t.Fatal(request)
			}
			s.none(t)
			s.brainSaid(ctx, types.ConversationRecord{ID: "answer", Text: "会議が1件あります。", Reference: "場所は未定。", GenerationID: gen,
				Metadata: map[string]any{types.BrainRequestMetadataKey: request.RequestID}})
			got := s.next(t).(types.EventResponseRequest)
			if got.Text != "会議が1件あります。" || got.Reference != "場所は未定。" || got.GenerationID != gen {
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
	s.record(ctx, spokenInput(ctx, "u", "明日の天気は？", "", s.cfg.Generation.Current(), true))
	gen := s.takeVoiceResponse(t)
	req := s.next(t).(types.EventBrainRequest)

	s.cfg.Pause.SpeechStarted()
	s.cfg.Pause.SpeechStopped(time.Hour)
	s.record(ctx, spokenInput(ctx, "backchannel", "うん", "", gen, false))
	if !resumed(s.cfg.Pause) {
		t.Fatal("相槌のあとは読み上げを再開する")
	}
	stale, cancel := context.WithCancel(ctx)
	cancel()
	s.record(ctx, spokenInput(stale, "old", "別の検索", "調べます", gen, true))
	s.settledVoice(t, "old")
	s.none(t)
	s.brainSaid(ctx, types.ConversationRecord{Text: "晴れです。", GenerationID: gen, Metadata: map[string]any{types.BrainRequestMetadataKey: req.RequestID}})
	if got := s.next(t).(types.EventResponseRequest); got.Text != "晴れです。" || got.GenerationID != gen {
		t.Fatal(got)
	}
	s.settledVoice(t, "u")
}

func TestBrainNoReplyEndsOnlyMatchingTurnWithoutSpeaking(t *testing.T) {
	s := testStage()
	ctx := t.Context()
	s.record(ctx, spokenInput(ctx, "u", "返答しないで", "", s.cfg.Generation.Current(), true))
	gen := s.takeVoiceResponse(t)
	req := s.next(t).(types.EventBrainRequest)
	s.brainSaid(ctx, types.ConversationRecord{Recipient: "別の相手", Metadata: map[string]any{types.BrainRequestMetadataKey: "other"}})
	if s.turn == nil {
		t.Fatal("別の応答でユーザーの返答待ちを終了した")
	}
	s.brainSaid(ctx, types.ConversationRecord{GenerationID: gen, Metadata: map[string]any{
		types.BrainRequestMetadataKey: req.RequestID, types.BrainNoReplyMetadataKey: true}})
	s.settledVoice(t, "u")
	s.none(t)
	if s.turn != nil {
		t.Fatal("無応答のため、返答待ちは終了する必要がある")
	}
}

func TestOutOfTurnWakeIsRetainedWhileBrainIsThinking(t *testing.T) {
	s := testStage()
	ctx := t.Context()
	s.record(ctx, spokenInput(ctx, "u", "明日の予定は？", "", s.cfg.Generation.Current(), true))
	gen := s.takeVoiceResponse(t)
	req := s.next(t).(types.EventBrainRequest)
	for _, source := range []string{"remind", types.TextInputSource, "claude_code", "custom_event"} {
		s.record(ctx, types.ConversationInput{
			Record: types.ConversationRecord{Role: types.RoleSystem, Source: source, Text: "知らせて", Routing: &types.ConversationRouting{BrainResponse: true, Whiteboard: true}}})
		external := s.next(t).(types.EventBrainRequest)
		if external.Wake != (source == "remind" || source == types.TextInputSource) {
			t.Fatal(external)
		}
		s.brainSaid(ctx, types.ConversationRecord{Text: source, Metadata: map[string]any{types.BrainRequestMetadataKey: external.RequestID, types.WakeMetadataKey: external.Wake}})
		s.none(t)
	}
	s.brainSaid(ctx, types.ConversationRecord{GenerationID: gen, Metadata: map[string]any{
		types.BrainRequestMetadataKey: req.RequestID, types.BrainNoReplyMetadataKey: true}})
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
	s.record(ctx, spokenInput(ctx, "first", "一つ目の情報は？", "", s.cfg.Generation.Current(), true))
	gen := s.takeVoiceResponse(t)
	req := s.next(t).(types.EventBrainRequest)
	s.record(ctx, spokenInput(ctx, "second", "ありがとう", "どういたしまして。", gen, false))
	s.takeVoiceResponse(t)
	s.next(t)
	s.settledVoice(t, "second")
	s.brainSaid(ctx, types.ConversationRecord{Text: "古い答え", GenerationID: gen, Metadata: map[string]any{types.BrainRequestMetadataKey: req.RequestID}})
	s.none(t)
}

func TestRoutingIsIndependentOfSourceAndDoesNotReplayUnknown(t *testing.T) {
	s := testStage()
	ctx := t.Context()
	r := types.ConversationRecord{ID: "test", Role: types.RoleUserPost, Source: types.TextInputSource, Text: "本文"}
	s.record(ctx, types.ConversationInput{Record: r})
	s.none(t)
	r.Routing = &types.ConversationRouting{RealtimeContext: true, Whiteboard: true}
	s.record(ctx, types.ConversationInput{Record: r, ModelAlreadyKnows: true})
	s.none(t)
	s.record(ctx, types.ConversationInput{Record: r})
	if got := s.next(t).(types.EventConversationInput); got.Record.ID != r.ID {
		t.Fatal(got)
	}
	s.none(t)
	r.Source = "other"
	r.Routing = &types.ConversationRouting{BrainResponse: true}
	s.record(ctx, types.ConversationInput{Record: r})
	if got := s.next(t).(types.EventBrainRequest); got.Input.ID != r.ID {
		t.Fatal(got)
	}
	s.none(t)
}
