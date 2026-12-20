package conversationflow

import (
	"context"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestRealtimeExecutionHandoffUsesChosenResponseOnce(t *testing.T) {
	s := testStage()
	ctx := context.Background()
	id := "utterance"
	user := types.ConversationRecord{ID: id, Role: types.RoleUser, Source: types.RealtimeSource, Text: "音読してください", GenerationID: s.cfg.Generation.Current()}
	s.committed(ctx, types.UtteranceCommitted{UtteranceID: id, GenerationID: user.GenerationID})
	s.next(t)
	s.candidateReady(ctx, types.ResponseCandidateResult{UtteranceID: id, Kind: types.CandidateRespond, Text: "続けます。", OK: true, Handoff: true})
	s.none(t)
	s.startTurn(ctx, user)
	decision := s.next(t).(types.EventDecisionRequest)
	s.judge(t, decision, types.DecisionRespond)
	if spoken := s.next(t).(types.EventResponseRequest); spoken.Text != "続けます。" || spoken.PlaybackReplyID != "" {
		t.Fatal(spoken)
	}
	request := s.next(t).(types.EventBrainRequest)
	if request.Input == nil || request.Input.ID != id || request.RealtimeHandoff == nil || request.RealtimeHandoff.SpokenReply != "続けます。" {
		t.Fatal(request)
	}
	s.candidateReady(ctx, types.ResponseCandidateResult{UtteranceID: id, Kind: types.CandidateRespond, Text: "重複", OK: true, Handoff: true})
	s.none(t)
}

func beginSilenceTest(t *testing.T) (*stage, types.EventPlaybackAcknowledged) {
	t.Helper()
	s := testStage()
	s.cfg.Display = display.NewStore()
	s.cfg.Display.Join("first", "スピーカー")
	s.record(t.Context(), types.ConversationInput{Record: types.ConversationRecord{Role: types.RoleUserPost, Source: types.TextInputSource, Text: "読んで"}, ModelShouldRespond: true})
	req := s.next(t).(types.EventBrainRequest)
	s.brainSaid(t.Context(), types.ConversationRecord{ID: "first-reply", Text: "前の段落", Metadata: map[string]any{types.BrainRequestMetadataKey: req.RequestID}})
	response := s.next(t).(types.EventResponseRequest)
	if response.PlaybackReplyID != "first-reply" || !s.silence.deadline.IsZero() {
		t.Fatal("生成・送信予約の時点では5秒を数えない", response)
	}
	_, rev := s.cfg.Display.ActiveSelection()
	return s, types.EventPlaybackAcknowledged{SelectionRevision: rev, ReplyID: response.PlaybackReplyID, PeerID: "first", GenerationID: s.cfg.Generation.Current()}
}

func TestSilenceWaitsForOneCurrentPlaybackAndCanContinue(t *testing.T) {
	s, ack := beginSilenceTest(t)
	ctx := t.Context()
	s.silenceElapsed(ctx)
	s.none(t)
	old := ack
	old.GenerationID--
	s.playbackAcknowledged(old)
	old = ack
	old.PeerID = "別端末"
	s.playbackAcknowledged(old)
	if !s.silence.deadline.IsZero() {
		t.Fatal("古い確認を受け付けた")
	}
	start := time.Now()
	s.playbackAcknowledged(ack)
	deadline := s.silence.deadline
	if deadline.Before(start.Add(5 * time.Second)) {
		t.Fatal("5秒待たない")
	}
	s.playbackAcknowledged(ack)
	if s.silence.deadline != deadline {
		t.Fatal("重複確認で時計を書き換えた")
	}
	s.silenceElapsed(ctx)
	followup := s.next(t).(types.EventBrainRequest)
	if followup.Silence == nil || followup.Silence.Reply.Text != "前の段落" {
		t.Fatal(followup)
	}
	s.silenceElapsed(ctx)
	s.none(t)
	s.brainSaid(ctx, types.ConversationRecord{ID: "second-reply", Text: "次の段落", GenerationID: followup.GenerationID,
		Metadata: map[string]any{types.BrainRequestMetadataKey: followup.RequestID, types.BrainReadAloudMetadataKey: true}})
	if got := s.next(t).(types.EventResponseRequest); got.PlaybackReplyID != "second-reply" || got.Text != "次の段落" {
		t.Fatal(got)
	}
	ack.ReplyID = "second-reply"
	s.playbackAcknowledged(ack)
	s.silenceElapsed(ctx)
	followup = s.next(t).(types.EventBrainRequest)
	s.brainSaid(ctx, types.ConversationRecord{GenerationID: followup.GenerationID,
		Metadata: map[string]any{types.BrainRequestMetadataKey: followup.RequestID, types.BrainNoReplyMetadataKey: true}})
	s.playbackAcknowledged(ack)
	s.silenceElapsed(ctx)
	s.none(t)
}

func TestSilenceCancelsForInputAndDisconnection(t *testing.T) {
	for name, interrupt := range map[string]types.Event{
		"話し始め": types.EventSpeechStart{},
		"文字入力": types.EventConversationInput{ConversationInput: types.ConversationInput{Record: types.ConversationRecord{Role: types.RoleUserPost, Source: types.TextInputSource, Text: "やめて"}}},
		"切断":   types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{PeerID: "first", Connected: false}},
	} {
		t.Run(name, func(t *testing.T) {
			s, ack := beginSilenceTest(t)
			s.playbackAcknowledged(ack)
			s.handle(t.Context(), interrupt)
			// 応答不要の文字入力なら、既存の参考情報通知だけが出る。
			if name == "文字入力" {
				s.next(t)
			}
			s.playbackAcknowledged(ack)
			s.silenceElapsed(t.Context())
			s.none(t)
		})
	}
}

func TestSilenceOrdinaryFollowupDoesNotChainAndLateReplyIgnored(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		s, ack := beginSilenceTest(t)
		s.playbackAcknowledged(ack)
		s.silenceElapsed(t.Context())
		req := s.next(t).(types.EventBrainRequest)
		if cancel {
			s.handle(t.Context(), types.EventSpeechStart{})
			if req.Silence.Context.Err() == nil {
				t.Fatal("処理中の依頼が取り消されていない")
			}
		}
		s.brainSaid(t.Context(), types.ConversationRecord{ID: "question", Text: "補足は必要？", GenerationID: req.GenerationID,
			Metadata: map[string]any{types.BrainRequestMetadataKey: req.RequestID}})
		if !cancel {
			if got := s.next(t).(types.EventResponseRequest); got.PlaybackReplyID != "" {
				t.Fatal(got)
			}
		}
		s.none(t)
	}
}

func TestSilenceDoesNotCarryAcrossAudioDeviceSwitch(t *testing.T) {
	s, ack := beginSilenceTest(t)
	s.playbackAcknowledged(ack)
	s.cfg.Display.Join("second", "別端末")
	if err := s.cfg.Display.Select("スピーカー"); err != nil {
		t.Fatal(err)
	}
	s.silenceElapsed(t.Context())
	s.none(t)
}

func TestNamedConversationDoesNotCancelUserPlaybackFollowup(t *testing.T) {
	const sender = "検証AI"
	for _, tc := range []struct {
		name  string
		input types.ConversationInput
	}{
		{"直接の依頼", types.ConversationInput{Record: types.ConversationRecord{External: true, Sender: sender, Role: types.RoleUserPost}, ModelShouldRespond: true}},
		{"非同期通知", types.ExternalInput(types.ConversationRecord{Role: types.RoleBackground, Source: "shell"}, []byte(`{"reply_to":"検証AI"}`))},
	} {
		for _, beforeAck := range []bool{true, false} {
			t.Run(tc.name+map[bool]string{true: "/再生完了前", false: "/再生完了後"}[beforeAck], func(t *testing.T) {
				s, ack := beginSilenceTest(t)
				if !beforeAck {
					s.playbackAcknowledged(ack)
				}
				deadline := s.silence.deadline
				s.record(t.Context(), tc.input)
				req := s.next(t).(types.EventBrainRequest)
				if req.ReplyTo() != sender {
					t.Fatal(req)
				}
				s.brainSaid(t.Context(), types.ConversationRecord{ID: "named-answer", Text: "外部への返答", Recipient: sender,
					Metadata: map[string]any{types.BrainRequestMetadataKey: req.RequestID}})
				s.none(t)
				if s.silence.deadline != deadline {
					t.Fatal("名前付き依頼が無音待ちを変更した")
				}
				if beforeAck {
					s.playbackAcknowledged(ack)
				}
				s.silenceElapsed(t.Context())
				followup := s.next(t).(types.EventBrainRequest)
				if followup.Silence == nil || followup.Silence.Reply.ID != ack.ReplyID {
					t.Fatal(followup)
				}
			})
		}
	}
}

func TestSilenceFailureDoesNotSpeakOrRearm(t *testing.T) {
	s, ack := beginSilenceTest(t)
	s.playbackAcknowledged(ack)
	s.silenceElapsed(t.Context())
	req := s.next(t).(types.EventBrainRequest)
	s.brainSaid(t.Context(), types.ConversationRecord{ID: "error", Text: "エラーのため答えを用意できませんでした。", Error: "無音への応答に読み上げる本文がありません", GenerationID: req.GenerationID,
		Metadata: map[string]any{types.BrainRequestMetadataKey: req.RequestID}})
	s.playbackAcknowledged(ack)
	s.silenceElapsed(t.Context())
	s.none(t)
}
