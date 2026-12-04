package conversationflow

import (
	"context"
	"strings"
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
	return &stage{cfg: Config{Generation: gen, Pause: playbackpause.NewStore()}, node: &graph.Stage{Downstream: make(chan types.Event, 20)}, candidates: map[string]*candidates{}}
}

func (s *stage) userSaid(text string) types.EventDecisionRequest {
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{
		Record: types.ConversationRecord{Role: types.RoleUser, Source: types.RealtimeSource, Text: text, GenerationID: s.cfg.Generation.Current()}, ModelAlreadyKnows: true}})
	return (<-s.node.Downstream).(types.EventDecisionRequest)
}

func (s *stage) brainAnswered(requestID, text string) {
	metadata := map[string]any{types.BrainRequestMetadataKey: requestID}
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{
		Record: types.ConversationRecord{Role: types.RoleBackground, Source: types.BrainSource, Text: text, Metadata: metadata}, ModelAlreadyKnows: true, UserAlreadyKnows: true}})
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

// 「Realtime がそのまま返す」なら、世代を進めて、その世代で応答を頼み、ターンを終える。
func TestRespondDecisionRequestsResponseAndEndsTurn(t *testing.T) {
	s := testStage()
	req := s.userSaid("おはよう")
	if req.GenerationID != s.cfg.Generation.Current() {
		t.Fatal(req)
	}
	gen := s.judge(t, req, types.DecisionRespond)
	res := s.next(t).(types.EventResponseRequest)
	if res.GenerationID != gen || res.Notice != respondNotice || res.NewGeneration {
		t.Fatal(res)
	}
	if s.turn != nil {
		t.Fatal("ターンが終わっていません")
	}
}

// 頭脳AIに任せたら、一次応答を頼み、最初の話す内容が届いたら本回答を頼んでターンを終える。
func TestDelegateDecisionAsksBrainAndSendsFirstResponseThenAnswer(t *testing.T) {
	s := testStage()
	req := s.userSaid("明日の予定も見て、どっちがいい？")
	gen := s.judge(t, req, types.DecisionDelegate)
	brain := s.next(t).(types.EventBrainRequest)
	if brain.GenerationID != gen {
		t.Fatal(brain)
	}
	first := s.next(t).(types.EventResponseRequest)
	if first.Text != firstResponseFallback || first.Notice != "" || first.GenerationID != gen {
		t.Fatal(first)
	}
	s.brainAnswered(brain.RequestID, "明後日がよい")
	answer := s.next(t).(types.EventResponseRequest)
	if !strings.Contains(answer.Notice, "明後日がよい") || answer.GenerationID != gen || answer.NewGeneration {
		t.Fatal(answer)
	}
	if s.turn != nil {
		t.Fatal("ターンが終わっていません")
	}
}

// 判定を待つ間に次の発話が来たら、古い発話の判定は使わない。世代が進んだら、古い頭脳AIの話す内容は伝えない。
func TestStaleDecisionAndAnswerAreDropped(t *testing.T) {
	s := testStage()
	old := s.userSaid("えっと")
	req := s.userSaid("電気消して")
	s.handle(context.Background(), types.EventDecision{Decision: types.Decision{TurnID: old.TurnID, GenerationID: old.GenerationID, Choice: types.DecisionRespond}})
	s.none(t)

	s.judge(t, req, types.DecisionDelegate)
	brain := s.next(t).(types.EventBrainRequest)
	s.next(t)
	s.cfg.Generation.Next()
	s.brainAnswered(brain.RequestID, "消したよ")
	s.none(t)
}

// もう少し聞く・応答しないと判定したときは、何も頼まずにターンを終える。
func TestWaitAndIgnoreEndTurnWithoutResponse(t *testing.T) {
	for _, choice := range []types.DecisionChoice{types.DecisionWait, types.DecisionIgnore} {
		s := testStage()
		before := s.cfg.Generation.Current()
		req := s.userSaid("うーん")
		s.judge(t, req, choice)
		s.none(t)
		if s.turn != nil || s.judging != nil || s.cfg.Generation.Current() != before {
			t.Fatal(choice)
		}
	}
}

// 頭脳AIが考えている間の相槌は、もう少し聞く・応答しないと判定されたら、ターンを続けて頭脳AIの答えを伝える。
func TestBackchannelKeepsTurn(t *testing.T) {
	for _, choice := range []types.DecisionChoice{types.DecisionWait, types.DecisionIgnore} {
		s := testStage()
		gen := s.judge(t, s.userSaid("明日の天気は？"), types.DecisionDelegate)
		brain := s.next(t).(types.EventBrainRequest)
		s.next(t)
		s.cfg.Pause.SpeechStarted()
		s.cfg.Pause.SpeechStopped(time.Hour)
		s.judge(t, s.userSaid("うん"), choice)
		s.none(t)
		if !resumed(s.cfg.Pause) {
			t.Fatal("相槌のあとに読み上げを再開していません", choice)
		}
		s.brainAnswered(brain.RequestID, "晴れ")
		answer := s.next(t).(types.EventResponseRequest)
		if !strings.Contains(answer.Notice, "晴れ") || answer.GenerationID != gen {
			t.Fatal(choice, answer)
		}
	}
}

// 割り込みと判定したら、止めていた読み上げを再開する（古い世代の音声は世代のフィルタが捨てる）。
func TestInterruptionResumesPlayback(t *testing.T) {
	s := testStage()
	s.cfg.Pause.SpeechStarted()
	s.cfg.Pause.SpeechStopped(time.Hour)
	s.judge(t, s.userSaid("止めて"), types.DecisionRespond)
	if !resumed(s.cfg.Pause) {
		t.Fatal("割り込みのあとに読み上げを再開していません")
	}
}

// 応答を求める記録は頭脳AIに回し、ターンの外の話す内容は、ターン中や判定待ちの間ならためて、終わってから新しい世代で頼む。
func TestOutOfTurnAnswerIsHeldDuringTurn(t *testing.T) {
	s := testStage()
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{Record: types.ConversationRecord{Role: types.RoleBackground, Source: "claude_code", Text: "終わった"}, ModelShouldRespond: true}})
	background := s.next(t).(types.EventBrainRequest)
	if background.GenerationID != 0 {
		t.Fatal(background)
	}
	s.userSaid("おはよう")
	s.brainAnswered(background.RequestID, "テストが直ったよ")
	s.none(t)
	// ユーザーが話しても、ターンの外の話す内容は捨てない。
	req := s.userSaid("ありがとう")
	s.judge(t, req, types.DecisionRespond)
	if res := s.next(t).(types.EventResponseRequest); res.NewGeneration {
		t.Fatal("ターンの応答より先に、ためた依頼を流しました", res)
	}
	held := s.next(t).(types.EventResponseRequest)
	if !held.NewGeneration || !strings.Contains(held.Notice, "テストが直ったよ") {
		t.Fatal(held)
	}
}

// 判定待ちの発話が応答しないと判定されたら、ためていたターンの外の話す内容を流す。
func TestOutOfTurnAnswerIsReleasedAfterIgnore(t *testing.T) {
	s := testStage()
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{Record: types.ConversationRecord{Role: types.RoleBackground, Source: "claude_code", Text: "終わった"}, ModelShouldRespond: true}})
	background := s.next(t).(types.EventBrainRequest)
	req := s.userSaid("テレビの声")
	s.brainAnswered(background.RequestID, "テストが直ったよ")
	s.none(t)
	s.judge(t, req, types.DecisionIgnore)
	if held := s.next(t).(types.EventResponseRequest); !held.NewGeneration {
		t.Fatal(held)
	}
}

// 応答を求めない記録は参考情報として応答生成側へ渡す。空の文字起こしではターンを始めず、止めていた読み上げを再開する。
func TestContextRecordIsForwardedAndEmptyUtteranceIsIgnored(t *testing.T) {
	s := testStage()
	input := types.ConversationInput{Record: types.ConversationRecord{Role: types.RoleSystem, Source: "user_location", Text: "外出した"}}
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: input})
	if e := s.next(t).(types.EventConversationInput); e.Record.Text != "外出した" {
		t.Fatal(e)
	}
	s.cfg.Pause.SpeechStarted()
	s.cfg.Pause.SpeechStopped(time.Hour)
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{Record: types.ConversationRecord{Role: types.RoleUser, Source: types.RealtimeSource, Text: ""}, ModelAlreadyKnows: true}})
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{Record: types.ConversationRecord{Role: types.RoleAgent, Source: types.RealtimeSource, Text: "はい"}, ModelAlreadyKnows: true}})
	s.none(t)
	if !resumed(s.cfg.Pause) {
		t.Fatal("空の文字起こしのあとに読み上げを再開していません")
	}
}

// 頭脳AIが考えている間にユーザーが割り込んでターンが置き換わったら、古いターンの答えは、あとで届いても伝えない。
func TestAnswerOfReplacedTurnIsDropped(t *testing.T) {
	s := testStage()
	s.judge(t, s.userSaid("電気消して"), types.DecisionDelegate)
	brain := s.next(t).(types.EventBrainRequest)
	s.next(t)
	s.judge(t, s.userSaid("やっぱりいいや"), types.DecisionRespond)
	s.next(t)
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{
		Record: types.ConversationRecord{Role: types.RoleBackground, Source: types.BrainSource, Text: "消した", GenerationID: brain.GenerationID,
			Metadata: map[string]any{types.BrainRequestMetadataKey: brain.RequestID}}, ModelAlreadyKnows: true}})
	s.none(t)
	if len(s.held) != 0 {
		t.Fatal("古いターンの答えをためました", s.held)
	}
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

// 話している途中で止めた印のある発話は、そのことを振り分けの依頼に渡す。
func TestPausedSpeechIsPassedToDecision(t *testing.T) {
	s := testStage()
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{
		Record: types.ConversationRecord{Role: types.RoleUser, Source: types.RealtimeSource, Text: "うん", Metadata: map[string]any{types.SpeechPausedMetadataKey: true}}, ModelAlreadyKnows: true}})
	if req := s.next(t).(types.EventDecisionRequest); !req.SpeechPaused {
		t.Fatal(req)
	}
	if req := s.userSaid("うん"); req.SpeechPaused {
		t.Fatal(req)
	}
}

// チャット画面での入力は、振り分けを通さず頭脳AIに任せる。世代は進めず、読み上げも止めない。
func TestChatInputGoesStraightToBrain(t *testing.T) {
	s := testStage()
	gen := s.cfg.Generation.Current()
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{
		Record: types.ConversationRecord{Role: types.RoleUser, Source: types.ChatSource, Text: "明日の予定は？"}, ModelAlreadyKnows: true}})
	req := s.next(t).(types.EventBrainRequest)
	if !req.Chat || req.GenerationID != 0 || req.RequestID == "" {
		t.Fatal(req)
	}
	s.none(t)
	if s.cfg.Generation.Current() != gen || s.turn != nil || s.judging != nil {
		t.Fatal("音声の会話の状態が変わりました")
	}
}

// 頭脳AIのチャットへの返答は画面に出すだけで、Realtime には渡さない。
func TestChatAnswerIsNotSpoken(t *testing.T) {
	s := testStage()
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{
		Record: types.ConversationRecord{Role: types.RoleAgent, Source: types.ChatSource, Text: "明日は予定がありません。"}, ModelAlreadyKnows: true}})
	s.none(t)
}
