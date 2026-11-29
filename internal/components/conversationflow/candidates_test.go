package conversationflow

import (
	"context"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// committed は、発話が確定したことを知らせ、候補を作らせる依頼を返す。
func (s *stage) committedUtterance(t *testing.T, id string) types.EventResponseCandidates {
	t.Helper()
	s.handle(context.Background(), types.EventUtteranceCommitted{UtteranceCommitted: types.UtteranceCommitted{UtteranceID: id, GenerationID: s.cfg.Generation.Current()}})
	return s.next(t).(types.EventResponseCandidates)
}

// saidWithID は、記録の ID を付けてユーザーの発話を届け、判定の依頼を返す。
func (s *stage) saidWithID(t *testing.T, id, text string) types.EventDecisionRequest {
	t.Helper()
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{
		Record: types.ConversationRecord{ID: id, Role: types.RoleUser, Source: types.RealtimeSource, Text: text, GenerationID: s.cfg.Generation.Current()}, ModelAlreadyKnows: true}})
	return s.next(t).(types.EventDecisionRequest)
}

func (s *stage) candidate(id string, kind types.CandidateKind, text string, ok bool) {
	s.handle(context.Background(), types.EventResponseCandidate{ResponseCandidateResult: types.ResponseCandidateResult{UtteranceID: id, Kind: kind, Text: text, OK: ok}})
}

func (s *stage) decide(req types.EventDecisionRequest, choice types.DecisionChoice) {
	s.handle(context.Background(), types.EventDecision{Decision: types.Decision{TurnID: req.TurnID, GenerationID: req.GenerationID, Choice: choice}})
}

// 音読本文が一次応答の候補より先に届いても、一次応答のあとに原文を直接発話させる。
func TestReadAloudWaitsForFirstCandidate(t *testing.T) {
	s := testStage()
	s.committedUtterance(t, "read")
	req := s.saidWithID(t, "read", "Drive の資料を読んで")
	s.decide(req, types.DecisionDelegate)
	brain := s.next(t).(types.EventBrainRequest)
	body := "本文の第1段落です。\n\n第2段落です。"
	s.handle(context.Background(), types.EventConversationInput{ConversationInput: types.ConversationInput{
		Record: types.ConversationRecord{Role: types.RoleBackground, Source: types.BrainSource, Text: body, GenerationID: req.GenerationID,
			Metadata: map[string]any{types.BrainRequestMetadataKey: brain.RequestID, types.BrainReadAloudMetadataKey: true}}, ModelAlreadyKnows: true}})
	s.none(t)
	s.candidate("read", types.CandidateFirst, "資料を確認するね。", true)
	first := s.next(t).(types.EventResponseRequest)
	answer := s.next(t).(types.EventResponseRequest)
	if first.Text != "資料を確認するね。" || answer.Text != body || answer.Notice != "" || answer.GenerationID != req.GenerationID {
		t.Fatal(first, answer)
	}
	if s.turn != nil {
		t.Fatal("音読本文を送ったあともターンが残っています")
	}
}

// 発話が確定したら、判定を待たずに、そのまま返す応答と一次応答の候補を作らせる。一次応答にだけ「答えを用意中。」を渡す。
func TestCommittedRequestsCandidates(t *testing.T) {
	s := testStage()
	req := s.committedUtterance(t, "1/u1")
	if req.UtteranceID != "1/u1" || req.GenerationID != s.cfg.Generation.Current() || len(req.Candidates) != 2 {
		t.Fatal(req)
	}
	if req.Candidates[0].Kind != types.CandidateRespond || req.Candidates[0].Notice != "" || req.Candidates[1].Kind != types.CandidateFirst || req.Candidates[1].Notice != firstResponseNotice {
		t.Fatal(req.Candidates)
	}
}

// そのまま返すと判定したら、先にできていた候補の文章をそのまま話させる。判定のあとにできあがった場合は、できあがってから話させる。
func TestRespondUsesCandidate(t *testing.T) {
	for _, readyFirst := range []bool{true, false} {
		s := testStage()
		s.committedUtterance(t, "1/u1")
		if readyFirst {
			s.candidate("1/u1", types.CandidateRespond, "おはよう！", true)
		}
		s.candidate("1/u1", types.CandidateFirst, "見てみるね", true)
		req := s.saidWithID(t, "1/u1", "おはよう")
		s.decide(req, types.DecisionRespond)
		if !readyFirst {
			s.none(t)
			s.candidate("1/u1", types.CandidateRespond, "おはよう！", true)
		}
		res := s.next(t).(types.EventResponseRequest)
		if res.Text != "おはよう！" || res.Notice != "" || res.GenerationID != req.GenerationID {
			t.Fatal(readyFirst, res)
		}
		if s.turn != nil || len(s.candidates) != 0 {
			t.Fatal("ターンを終えて候補を忘れる必要があります", s.turn, s.candidates)
		}
	}
}

// 頭脳AIに任せたら、一次応答の候補を話させ、頭脳AIの答えはそのあとに話させる。
// 答えが一次応答の候補より先に届いたら、一次応答を話させるまで持っておく。
func TestDelegateSpeaksFirstCandidateThenAnswer(t *testing.T) {
	s := testStage()
	s.committedUtterance(t, "1/u1")
	req := s.saidWithID(t, "1/u1", "明日の予定は？")
	s.decide(req, types.DecisionDelegate)
	brain := s.next(t).(types.EventBrainRequest)
	s.none(t)
	s.brainAnswered(brain.RequestID, "明日は会議が1件", false)
	s.none(t)
	s.candidate("1/u1", types.CandidateFirst, "予定をのぞいてみるね", true)
	first := s.next(t).(types.EventResponseRequest)
	if first.Text != "予定をのぞいてみるね" || first.Notice != "" {
		t.Fatal(first)
	}
	answer := s.next(t).(types.EventResponseRequest)
	if !strings.Contains(answer.Notice, "明日は会議が1件") || answer.Text != "" {
		t.Fatal(answer)
	}
	if s.turn != nil {
		t.Fatal("ターンが終わっていません")
	}
}

// 候補を作れなかったら、今までどおり判定のあとに応答を作らせる。
func TestFailedCandidateFallsBackToResponse(t *testing.T) {
	s := testStage()
	s.committedUtterance(t, "1/u1")
	req := s.saidWithID(t, "1/u1", "明日の予定は？")
	s.decide(req, types.DecisionDelegate)
	s.next(t)
	s.candidate("1/u1", types.CandidateFirst, "", false)
	first := s.next(t).(types.EventResponseRequest)
	if first.Text != "" || first.Notice != firstResponseNotice {
		t.Fatal(first)
	}
}

// もう少し聞く・応答しないなら、候補は使わずに忘れる。
func TestIgnoreDropsCandidates(t *testing.T) {
	s := testStage()
	s.committedUtterance(t, "1/u1")
	s.candidate("1/u1", types.CandidateRespond, "おはよう！", true)
	req := s.saidWithID(t, "1/u1", "えーと")
	s.decide(req, types.DecisionIgnore)
	s.none(t)
	if len(s.candidates) != 0 {
		t.Fatal(s.candidates)
	}
	// 判定のあとに届いた候補も使わない。
	s.candidate("1/u1", types.CandidateFirst, "見てみるね", true)
	s.none(t)
}

// ユーザーが話し足して古くなった発話の候補は、次の発話が確定したときに忘れる。
func TestStaleCandidatesAreForgotten(t *testing.T) {
	s := testStage()
	s.committedUtterance(t, "1/u1")
	s.cfg.Generation.Next()
	s.committedUtterance(t, "1/u2")
	if _, ok := s.candidates["1/u1"]; ok || len(s.candidates) != 1 {
		t.Fatal(s.candidates)
	}
}
