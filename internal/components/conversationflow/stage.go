// Package conversationflow は会話の流れを決める。会話の記録（conversationrecorder が保存したもの）を受け取り、
// ユーザーの発話なら振り分け（decision）を頼み、判定結果に応じて頭脳AI（brain）に任せたり、realtime-response に応答を頼んだりする。
// 後から届いた結果や知らせで応答を求めるもの（ModelShouldRespond）は、頭脳AIに回す。
//
// 書き起こし・振り分けを待ってから応答を作ると、一次応答まで時間がかかる。そこで、発話が確定した時点で
// 「そのまま返す場合の応答」と「頭脳AIに任せる場合の一次応答」の候補を realtime-response に作らせておき、
// 判定が出たら使うほうを話させる。何を・いつ・どの順で話すかはここで決め、realtime-response は頼まれたものを作って話すだけにする。
package conversationflow

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/generation"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type Config struct {
	Generation *generation.Store
}

// turn は、ユーザーの発話1回への対応。判定待ちか、頭脳AIの最初の話す内容を待っている間だけ持つ。
type turn struct {
	id         string
	generation types.GenerationID
	// utterance は、この発話の記録の ID。先に作らせた候補を探すのに使う。
	utterance string
	// brainRequest は、頭脳AIに任せたときの依頼の ID。判定待ちの間は空。
	brainRequest string
	// waiting は、判定が出て、話させる候補ができあがるのを待っているときの、その候補の種類。
	waiting types.CandidateKind
	// firstSpoken は、頭脳AIに任せたとき、一次応答をもう話させたか。頭脳AIの答えは、一次応答のあとに話させる。
	firstSpoken bool
	// answer は、一次応答より先に届いた頭脳AIの答え。answered は、答えが届いたか（何も話さない答えを含む）。
	answer   *types.ResponseRequest
	answered bool
}

// candidates は、発話1回に対して先に作らせた候補。できあがった文章と、作れなかったかを持つ。
type candidates struct {
	generation types.GenerationID
	texts      map[types.CandidateKind]string
	done       map[types.CandidateKind]bool
}

type stage struct {
	node *graph.Stage
	cfg  Config
	turn *turn
	// held は、ターンの途中に届いた、ターンの外の応答依頼。ターンが終わったら届いた順に流す。
	held []types.ResponseRequest
	// candidates は、発話の記録の ID ごとの、先に作らせた候補。
	candidates map[string]*candidates
}

func NewStage(cfg Config) (*graph.Stage, error) {
	if cfg.Generation == nil {
		return nil, fmt.Errorf("conversationflow: 世代のStoreが必要")
	}
	s := &stage{cfg: cfg, candidates: map[string]*candidates{}}
	s.node = &graph.Stage{Name: "conversationflow", Upstream: make(chan types.Event), Downstream: make(chan types.Event), Run: s.run, CloseFn: func() error { return nil }}
	return s.node, nil
}

func (s *stage) run(ctx context.Context) {
	defer close(s.node.Downstream)
	for {
		e, ok := s.node.Receive(ctx)
		if !ok {
			return
		}
		s.handle(ctx, e)
	}
}

func (s *stage) emit(ctx context.Context, e types.Event) {
	select {
	case s.node.Downstream <- e:
	case <-ctx.Done():
	}
}

func (s *stage) handle(ctx context.Context, e types.Event) {
	switch e := e.(type) {
	case types.EventConversationInput:
		s.record(ctx, e.ConversationInput)
	case types.EventDecision:
		s.decided(ctx, e.Decision)
	case types.EventUtteranceCommitted:
		s.committed(ctx, e.UtteranceCommitted)
	case types.EventResponseCandidate:
		s.candidateReady(ctx, e.ResponseCandidateResult)
	}
}

// committed は、発話が確定したら、判定を待たずに応答の候補を作らせる。
func (s *stage) committed(ctx context.Context, u types.UtteranceCommitted) {
	// ユーザーが話し足して古くなった発話の候補は、もう使わないので忘れる。
	for id, c := range s.candidates {
		if c.generation != 0 && !s.cfg.Generation.IsCurrent(c.generation) {
			delete(s.candidates, id)
		}
	}
	s.candidates[u.UtteranceID] = &candidates{generation: u.GenerationID, texts: map[types.CandidateKind]string{}, done: map[types.CandidateKind]bool{}}
	s.emit(ctx, types.EventResponseCandidates{ResponseCandidatesRequest: types.ResponseCandidatesRequest{UtteranceID: u.UtteranceID, GenerationID: u.GenerationID,
		Candidates: []types.ResponseCandidate{{Kind: types.CandidateRespond}, {Kind: types.CandidateFirst, Notice: firstResponseNotice}}}})
}

// candidateReady は、できあがった候補を覚え、判定が出てその候補を待っていたターンを進める。
func (s *stage) candidateReady(ctx context.Context, r types.ResponseCandidateResult) {
	c := s.candidates[r.UtteranceID]
	if c == nil {
		return
	}
	c.done[r.Kind] = true
	if r.OK {
		c.texts[r.Kind] = r.Text
	}
	if t := s.turn; t != nil && t.utterance == r.UtteranceID && t.waiting == r.Kind {
		s.proceed(ctx, t)
	}
}

func (s *stage) record(ctx context.Context, input types.ConversationInput) {
	record := input.Record
	switch {
	case !input.ModelAlreadyKnows && input.ModelShouldRespond:
		// 後から届いた結果や知らせへの対応は、頭脳AIが会話の履歴を読んで考える。
		s.emit(ctx, types.EventBrainRequest{BrainRequest: types.BrainRequest{RequestID: uuid.NewString()}})
	case !input.ModelAlreadyKnows:
		// 応答を求めない記録は、参考情報として Realtime の会話に入れるだけ。
		s.emit(ctx, types.EventConversationInput{ConversationInput: input})
	case record.Source == types.BrainSource:
		s.brainSaid(ctx, record)
	case record.Role == types.RoleUser && record.Source == types.RealtimeSource && strings.TrimSpace(record.Text) != "":
		s.startTurn(ctx, record)
	}
}

// startTurn はユーザーの発話でターンを始め、振り分けを頼む。前のターンが残っていても、新しい発話で置き換える。
func (s *stage) startTurn(ctx context.Context, record types.ConversationRecord) {
	// 文字起こしが届く前にユーザーがまた話し始めていれば、その発話の記録でターンを始める。
	if record.GenerationID != 0 && !s.cfg.Generation.IsCurrent(record.GenerationID) {
		return
	}
	s.turn = &turn{id: uuid.NewString(), generation: record.GenerationID, utterance: record.ID}
	s.emit(ctx, types.EventDecisionRequest{DecisionRequest: types.DecisionRequest{TurnID: s.turn.id, GenerationID: record.GenerationID}})
}

// current は、判定や話す内容が今のターンのもので、まだ世代が進んでいないかを返す。
func (s *stage) current(t *turn) bool {
	return t != nil && t == s.turn && (t.generation == 0 || s.cfg.Generation.IsCurrent(t.generation))
}

func (s *stage) decided(ctx context.Context, d types.Decision) {
	t := s.turn
	if t == nil || t.id != d.TurnID || t.brainRequest != "" {
		return
	}
	if !s.current(t) {
		s.endTurn(ctx)
		return
	}
	switch d.Choice {
	case types.DecisionRespond:
		t.waiting = types.CandidateRespond
		s.proceed(ctx, t)
	case types.DecisionDelegate:
		t.brainRequest = uuid.NewString()
		s.emit(ctx, types.EventBrainRequest{BrainRequest: types.BrainRequest{RequestID: t.brainRequest, GenerationID: t.generation}})
		// 頭脳AIが考えている間の沈黙を、一次応答で埋める。頭脳AIの話す内容は、この応答の後に並ぶ。
		t.waiting = types.CandidateFirst
		s.proceed(ctx, t)
	default:
		// もう少し聞く・応答しない。どちらも何もせず、次の発話を待つ。作らせた候補は使わない。
		s.endTurn(ctx)
	}
}

// proceed は、判定で決めた候補ができあがっていれば話させ、ターンを進める。
// 候補を作らせていない、または作れなかったときは、今までどおり判定のあとに応答を作らせる。
func (s *stage) proceed(ctx context.Context, t *turn) {
	if !s.current(t) {
		s.endTurn(ctx)
		return
	}
	c := s.candidates[t.utterance]
	if c != nil && !c.done[t.waiting] {
		return
	}
	req := types.ResponseRequest{GenerationID: t.generation}
	if c != nil && c.texts[t.waiting] != "" {
		req.Text = c.texts[t.waiting]
	} else if t.waiting == types.CandidateFirst {
		req.Notice = firstResponseNotice
	}
	s.emit(ctx, types.EventResponseRequest{ResponseRequest: req})
	if t.waiting == types.CandidateRespond {
		s.endTurn(ctx)
		return
	}
	t.waiting = ""
	t.firstSpoken = true
	// 頭脳AIの答えが一次応答より先に届いていたら、ここで続けて話させる。
	if t.answered {
		if t.answer != nil {
			s.emit(ctx, types.EventResponseRequest{ResponseRequest: *t.answer})
		}
		s.endTurn(ctx)
	}
}

// brainSaid は頭脳AIの話す内容を伝えさせる。今のターンで任せた依頼の最初の答えならターンの中、それ以外はターンの外の発話として扱う。
func (s *stage) brainSaid(ctx context.Context, record types.ConversationRecord) {
	requestID, _ := record.Metadata[types.BrainRequestMetadataKey].(string)
	silent, _ := record.Metadata[types.BrainSilentMetadataKey].(bool)
	t := s.turn
	if t != nil && t.brainRequest != "" && t.brainRequest == requestID {
		// ユーザーが話し足していたら、古い答えは伝えない。
		if !s.current(t) {
			s.endTurn(ctx)
			return
		}
		var answer *types.ResponseRequest
		if !silent {
			response := brainResponse(record)
			response.GenerationID = t.generation
			answer = &response
		}
		// 一次応答の候補がまだできあがっていなければ、一次応答を話させるまで答えを持っておく。
		if !t.firstSpoken {
			t.answer, t.answered = answer, true
			return
		}
		if answer != nil {
			s.emit(ctx, types.EventResponseRequest{ResponseRequest: *answer})
		}
		s.endTurn(ctx)
		return
	}
	// ユーザーの発話から任せた依頼（世代つき）の答えなのに、今のターンのものでなければ、ユーザーが話し足してターンが置き換わったあとに届いた古い答え。伝えない。
	if silent || record.GenerationID != 0 {
		return
	}
	// ターンの外の発話（後から届いた結果への対応など）は、ユーザーが話しても捨てない。ターンの途中なら、終わるまでためておく。
	req := brainResponse(record)
	req.NewGeneration = true
	if s.turn != nil {
		s.held = append(s.held, req)
		return
	}
	s.emit(ctx, types.EventResponseRequest{ResponseRequest: req})
}

// endTurn はターンを終え、ためていた応答依頼を流す。このターンの発話に作らせた候補は、もう使わないので忘れる。
func (s *stage) endTurn(ctx context.Context) {
	if s.turn != nil {
		delete(s.candidates, s.turn.utterance)
	}
	s.turn = nil
	held := s.held
	s.held = nil
	for _, req := range held {
		s.emit(ctx, types.EventResponseRequest{ResponseRequest: req})
	}
}

// firstResponseNotice は、先に作る一次応答にも、まだ結果がないことを明示する指示。
// brainNotice は、結果が届いたあとに Realtime の会話へ足す内容。
const firstResponseNotice = "答えを用意中。依頼を受け取ったことだけを短く伝えてください。取得結果や利用できる機能はまだ確認していないので、できる・できないの判断、本文の貼り付けの要求、依頼への回答はしないでください。"

// brainResponse は、通常回答は Realtime に言い直させ、音読本文は既存の直接発話経路に渡す。
func brainResponse(record types.ConversationRecord) types.ResponseRequest {
	if literal, _ := record.Metadata[types.BrainReadAloudMetadataKey].(bool); literal {
		return types.ResponseRequest{Text: record.Text}
	}
	return types.ResponseRequest{Notice: brainNotice(record.Text)}
}

func brainNotice(text string) string {
	return "## 用意した内容\n" + text
}
