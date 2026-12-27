package conversationflow

import (
	"fmt"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func beginSilenceTest(t *testing.T) (*stage, types.EventPlaybackAcknowledged) {
	t.Helper()
	s := testStage()
	s.cfg.Display = display.NewStore()
	s.cfg.Display.Join("first", "スピーカー")
	s.cfg.Generation.Next()
	s.record(t.Context(), types.ConversationInput{Role: types.RoleUserPost, Source: types.TextInputSource, Record: types.ConversationRecord{Text: "読んで"}, ConversationFlags: types.ConversationFlags{ModelShouldRespond: true}}, "")
	req := s.next(t).(types.EventBrainRequest)
	s.brainSaid(t.Context(), types.EventBrainDecision{RequestID: req.RequestID, FollowUpOnSilence: true, Record: types.ConversationInput{ID: "first-reply", Record: types.ConversationRecord{Text: "前の段落"}}})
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
	if followup.Silence == nil || followup.Silence.Reply.TextRecord().Text != "前の段落" {
		t.Fatal(followup)
	}
	s.silenceElapsed(ctx)
	s.none(t)
	s.brainSaid(ctx, types.EventBrainDecision{RequestID: followup.RequestID, FollowUpOnSilence: true, GenerationID: followup.GenerationID, Record: types.ConversationInput{ID: "second-reply",
		Record: types.ConversationRecord{Text: "次の段落"},
	}})
	if got := s.next(t).(types.EventResponseRequest); got.PlaybackReplyID != "second-reply" || got.Text != "次の段落" {
		t.Fatal(got)
	}
	ack.ReplyID = "second-reply"
	s.playbackAcknowledged(ack)
	s.silenceElapsed(ctx)
	followup = s.next(t).(types.EventBrainRequest)
	s.brainSaid(ctx, types.EventBrainDecision{RequestID: followup.RequestID, NoReply: true, FollowUpOnSilence: true, GenerationID: followup.GenerationID, Record: types.ConversationInput{
		Record: types.ConversationRecord{},
	}})
	s.playbackAcknowledged(ack)
	s.silenceElapsed(ctx)
	s.none(t)
}

func TestSilenceCancelsForInputAndDisconnection(t *testing.T) {
	for name, interrupt := range map[string]types.Event{
		"話し始め": types.EventSpeechStart{},
		"文字入力": types.EventConversationInput{ConversationInput: types.ConversationInput{Role: types.RoleUserPost, Source: types.TextInputSource, Record: types.ConversationRecord{Text: "やめて"}, ConversationFlags: types.ConversationFlags{RealtimeContext: true}}},
		"切断":   types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{PeerID: "first", Connected: false}},
	} {
		t.Run(name, func(t *testing.T) {
			s, ack := beginSilenceTest(t)
			s.playbackAcknowledged(ack)
			s.handle(t.Context(), interrupt)
			s.playbackAcknowledged(ack)
			s.silenceElapsed(t.Context())
			s.none(t)
		})
	}
}

func TestSilenceRechecksOptInAndResetsNumberOnNewInput(t *testing.T) {
	s, ack := beginSilenceTest(t)
	ctx := t.Context()
	for n := 1; n <= 4; n++ {
		s.playbackAcknowledged(ack)
		s.silenceElapsed(ctx)
		request := s.next(t).(types.EventBrainRequest)
		if request.Silence == nil || request.Silence.Number != n || request.Silence.Reply.ID != ack.ReplyID {
			t.Fatal(request)
		}
		record := types.ConversationInput{ID: fmt.Sprintf("followup-%d", n),
			Record: types.ConversationRecord{Text: fmt.Sprintf("続き%d。", n)},
		}
		s.brainSaid(ctx, types.EventBrainDecision{Record: record, RequestID: request.RequestID, GenerationID: request.GenerationID, FollowUpOnSilence: n < 4})
		got := s.next(t).(types.EventResponseRequest)
		wantID := record.ID
		if n == 4 {
			wantID = ""
		}
		if got.Text != record.TextRecord().Text || got.PlaybackReplyID != wantID {
			t.Fatalf("%d回目: %+v", n, got)
		}
		// 同じ応答や前の再生完了が届き直しても、別の発話や無音待ちを始めない。
		s.brainSaid(ctx, types.EventBrainDecision{Record: record, RequestID: request.RequestID, GenerationID: request.GenerationID, FollowUpOnSilence: n < 4})
		s.playbackAcknowledged(ack)
		s.silenceElapsed(ctx)
		s.none(t)
		ack.ReplyID = record.ID
	}
	s.playbackAcknowledged(ack)
	s.silenceElapsed(ctx)
	s.none(t)

	s.record(ctx, types.ConversationInput{Role: types.RoleUserPost, Source: types.TextInputSource, Record: types.ConversationRecord{Text: "続けて"}, ConversationFlags: types.ConversationFlags{ModelShouldRespond: true}}, "")
	req := s.next(t).(types.EventBrainRequest)
	s.brainSaid(ctx, types.EventBrainDecision{RequestID: req.RequestID, FollowUpOnSilence: true, Record: types.ConversationInput{ID: "new-reply", Record: types.ConversationRecord{Text: "新しい返答"}}})
	got := s.next(t).(types.EventResponseRequest)
	ack.ReplyID = got.PlaybackReplyID
	s.playbackAcknowledged(ack)
	s.silenceElapsed(ctx)
	next := s.next(t).(types.EventBrainRequest)
	if next.Silence.Number != 1 {
		t.Fatal(next.Silence)
	}
	s.brainSaid(ctx, types.EventBrainDecision{RequestID: next.RequestID, FollowUpOnSilence: true, GenerationID: next.GenerationID, Record: types.ConversationInput{ID: "next-followup",
		Record: types.ConversationRecord{Text: "新しい追い発話"},
	}})
	if got = s.next(t).(types.EventResponseRequest); got.PlaybackReplyID != "next-followup" {
		t.Fatalf("ユーザーの入力後には追い発話を最初から数える: %+v", got)
	}
}

func TestSilenceInterruptedFollowupDoesNotSpeak(t *testing.T) {
	s, ack := beginSilenceTest(t)
	s.playbackAcknowledged(ack)
	s.silenceElapsed(t.Context())
	req := s.next(t).(types.EventBrainRequest)
	s.handle(t.Context(), types.EventSpeechStart{})
	if req.Silence.Context.Err() == nil {
		t.Fatal("処理中の依頼が取り消されていない")
	}
	s.brainSaid(t.Context(), types.EventBrainDecision{RequestID: req.RequestID, FollowUpOnSilence: true, GenerationID: req.GenerationID, Record: types.ConversationInput{ID: "question",
		Record: types.ConversationRecord{Text: "補足は必要？"},
	}})
	s.none(t)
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
		{"直接の依頼", types.ConversationInput{External: true, Sender: sender, Role: types.RoleUserPost, Record: types.ConversationRecord{}, ConversationFlags: types.ConversationFlags{ModelShouldRespond: true}}},
		{"非同期通知", types.ExternalInput(types.ConversationInput{Role: types.RoleBackground, Source: "shell", Record: types.ConversationRecord{}}, []byte(`{"reply_to":"検証AI"}`))},
	} {
		for _, beforeAck := range []bool{true, false} {
			t.Run(tc.name+map[bool]string{true: "/再生完了前", false: "/再生完了後"}[beforeAck], func(t *testing.T) {
				s, ack := beginSilenceTest(t)
				if !beforeAck {
					s.playbackAcknowledged(ack)
				}
				deadline := s.silence.deadline
				if tc.input.Sender == "" {
					s.deliveries[tc.input.ID] = types.EventConversationDelivery{ReplyTo: sender}
				}
				s.record(t.Context(), tc.input, "")
				req := s.next(t).(types.EventBrainRequest)
				if req.ReplyTo() != sender {
					t.Fatal(req)
				}
				s.brainSaid(t.Context(), types.EventBrainDecision{RequestID: req.RequestID, FollowUpOnSilence: true, Record: types.ConversationInput{ID: "named-answer", Recipient: sender,
					Record: types.ConversationRecord{Text: "外部への返答"},
				}})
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
	s.brainSaid(t.Context(), types.EventBrainDecision{RequestID: req.RequestID, FollowUpOnSilence: true, GenerationID: req.GenerationID, Record: types.ConversationInput{Error: "無音への応答に読み上げる本文がありません", ID: "error",
		Record: types.ConversationRecord{Text: "エラーのため答えを用意できませんでした。"},
	}})
	s.playbackAcknowledged(ack)
	s.silenceElapsed(t.Context())
	s.none(t)
}

func TestNormalBrainReplyDefaultsToNoSilenceRequest(t *testing.T) {
	for _, mode := range []string{"省略", "false"} {
		t.Run(mode, func(t *testing.T) {
			s := testStage()
			s.cfg.Display = display.NewStore()
			s.cfg.Display.Join("speaker", "スピーカー")
			ctx := t.Context()
			s.handle(ctx, types.EventConversationInput{ConversationInput: types.ConversationInput{Role: types.RoleUserPost, Source: types.TextInputSource, Record: types.ConversationRecord{Text: "何時？"}, ConversationFlags: types.ConversationFlags{ModelShouldRespond: true}}})
			id := s.next(t).(types.EventBrainRequest).RequestID
			s.brainSaid(ctx, types.EventBrainDecision{RequestID: id, Record: types.ConversationInput{Source: types.BrainSource, ID: "time", Record: types.ConversationRecord{Text: "10時です。"}}})
			response := s.next(t).(types.EventResponseRequest)
			if response.Text != "10時です。" || response.PlaybackReplyID != "" {
				t.Fatal(response)
			}
			_, rev := s.cfg.Display.ActiveSelection()
			s.handle(ctx, types.EventPlaybackAcknowledged{ReplyID: "time", PeerID: "speaker", GenerationID: s.cfg.Generation.Current(), SelectionRevision: rev})
			if !s.silence.deadline.IsZero() {
				t.Fatal("不要な無音タイマー")
			}
			s.silenceElapsed(ctx)
			s.none(t)
		})
	}
}
