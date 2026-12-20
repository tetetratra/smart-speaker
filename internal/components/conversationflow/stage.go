// Package conversationflow は会話の流れを決める。会話の記録（conversationrecorder が保存したもの）を受け取り、
// ユーザーの発話なら振り分け（decision）を頼み、判定結果に応じて頭脳AI（brain）に任せたり、realtime-response に応答を頼んだりする。
// 画面からの文字入力や、後から届いた結果・知らせで応答を求めるもの（ModelShouldRespond）は、頭脳AIに回す。
//
// 書き起こし・振り分けを待ってから応答を作ると、一次応答まで時間がかかる。そこで、発話が確定した時点で
// 「そのまま返す場合の応答」と「頭脳AIに任せる場合の一次応答」の候補を realtime-response に作らせておき、
// 判定が出たら使うほうを話させる。何を・いつ・どの順で話すかはここで決め、realtime-response は頼まれたものを作って話すだけにする。
//
// ユーザーが話し始めると読み上げは一時停止する（playbackpause）。相槌かもしれないので、その時点では世代を進めない。
// 判定が「そのまま返す」「頭脳AIに任せる」なら、ここで世代を進めて止めていた読み上げと前のターンを捨てる。
// 「もう少し聞く」「応答しない」なら、前のターンは続けたまま、止めていた読み上げを再開する。
package conversationflow

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type Config struct {
	Generation *generation.Store
	Pause      *playbackpause.Store
	Display    *display.Store
}

// turn は、ユーザーの発話1回への対応。判定待ちの間は judging に、判定で応答すると決まったら turn に置き、
// 話させる候補や頭脳AIの最初の話す内容を待っている間だけ持つ。
type turn struct {
	id         string
	generation types.GenerationID
	// utterance は、この発話の記録の ID。先に作らせた候補を探すのに使う。
	utterance string
	input     *types.ConversationRecord
	// brainRequest は、頭脳AIに任せたときの依頼の ID。判定待ちの間は空。
	brainRequest string
	// waiting は、判定が出て、話させる候補ができあがるのを待っているときの、その候補の種類。
	waiting types.CandidateKind
	// firstSpoken は、頭脳AIに任せたとき、一次応答をもう話させたか。頭脳AIの答えは、一次応答のあとに話させる。
	firstSpoken bool
	// answer は、一次応答より先に届いた頭脳AIの答え。
	answer *types.ResponseRequest
}

// candidates は、発話1回に対して先に作らせた候補。できあがった文章と、作れなかったかを持つ。
type candidates struct {
	generation types.GenerationID
	texts      map[types.CandidateKind]string
	done       map[types.CandidateKind]bool
	handoff    bool
}

type stage struct {
	node *graph.Stage
	cfg  Config
	// turn は、応答すると判定して進めているターン。judging は、判定を待っている発話のターン。
	// 相槌のような発話で進めているターンを失わないよう、判定が出るまでは別に持つ。
	turn, judging *turn
	// held は、ターンの途中や判定待ちの間に届いた、ターンの外の応答依頼。どちらもなくなったら届いた順に流す。
	held []types.ResponseRequest
	// candidates は、発話の記録の ID ごとの、先に作らせた候補。
	candidates map[string]*candidates
	silence    silenceState
}

func NewStage(cfg Config) (*graph.Stage, error) {
	if cfg.Generation == nil {
		return nil, fmt.Errorf("conversationflow: 世代のStoreが必要")
	}
	if cfg.Pause == nil {
		return nil, fmt.Errorf("conversationflow: 一時停止のStoreが必要")
	}
	s := &stage{cfg: cfg, candidates: map[string]*candidates{}}
	s.node = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), Run: s.run, CloseFn: func() error { return nil }}
	return s.node, nil
}

func (s *stage) run(ctx context.Context) {
	defer close(s.node.Downstream)
	defer s.cancelSilence()
	for {
		wait := ctx
		cancel := func() {}
		if !s.silence.deadline.IsZero() {
			wait, cancel = context.WithDeadline(ctx, s.silence.deadline)
		}
		e, ok := s.node.Receive(wait)
		expired := wait.Err() == context.DeadlineExceeded
		cancel()
		if !ok {
			if expired && ctx.Err() == nil {
				s.silenceElapsed(ctx)
				continue
			}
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
	case types.EventSpeechStart:
		s.cancelSilence()
	case types.EventPlaybackAcknowledged:
		s.playbackAcknowledged(e)
	case types.EventRTCPeerOutputSink:
		if !e.Connected && e.PeerID == s.silence.peerID {
			s.cancelSilence()
		}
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
		Candidates: []types.ResponseCandidate{{Kind: types.CandidateRespond, Notice: respondNotice}, {Kind: types.CandidateFirst, Notice: firstResponseNotice}}}})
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
		if r.Kind == types.CandidateRespond {
			c.handoff = r.Handoff
		}
	}
	if t := s.turn; t != nil && t.utterance == r.UtteranceID && t.waiting == r.Kind {
		s.proceed(ctx, t)
	}
}

func (s *stage) record(ctx context.Context, input types.ConversationInput) {
	record := input.Record
	if record.Source == types.TextInputSource && record.Role == types.RoleUserPost {
		s.cancelSilence()
	}
	switch {
	case !input.ModelAlreadyKnows && input.ModelShouldRespond:
		// 文字入力や、後から届いた結果・知らせへの対応は、頭脳AIが会話の履歴を読んで考える。
		request := types.BrainRequest{RequestID: uuid.NewString(), Input: &record,
			Wake: record.Source == "remind" || record.Source == types.TextInputSource}
		// 名前付きの相手へ返す依頼は、再生中の会話やその無音待ちを置き換えない。
		if request.ReplyTo() == "" {
			s.expectBrainReply(request.RequestID)
		}
		s.emit(ctx, types.EventBrainRequest{BrainRequest: request})
	case !input.ModelAlreadyKnows && record.Source == types.TextInputSource && record.Text == "" && len(record.Images) > 0:
		// 画像だけの記録は履歴から後で参照する。Realtime に空のテキストを渡さない。
	case !input.ModelAlreadyKnows:
		// 応答を求めない記録は、参考情報として Realtime の会話に入れるだけ。
		s.emit(ctx, types.EventConversationInput{ConversationInput: input})
	case record.Source == types.BrainSource:
		s.brainSaid(ctx, record)
	case record.Role == types.RoleUser && record.Source == types.RealtimeSource && strings.TrimSpace(record.Text) != "":
		s.startTurn(ctx, record)
	case record.Role == types.RoleUser && record.Source == types.RealtimeSource:
		// 書き起こしが空なのは、咳や物音を発話と誤って区切ったとき。応答しないと判定されたときと同じく、読み上げを再開する。
		s.cfg.Pause.Resume()
	}
}

// startTurn はユーザーの発話の判定を頼む。進めているターンは、判定が出るまでそのまま続ける。
// 前の発話の判定を待っている間に次の発話が来たら、新しいほうの判定だけを使う。
func (s *stage) startTurn(ctx context.Context, record types.ConversationRecord) {
	if s.judging != nil {
		delete(s.candidates, s.judging.utterance)
	}
	s.judging = &turn{id: uuid.NewString(), generation: record.GenerationID, utterance: record.ID, input: &record}
	paused, _ := record.Metadata[types.SpeechPausedMetadataKey].(bool)
	s.emit(ctx, types.EventDecisionRequest{DecisionRequest: types.DecisionRequest{TurnID: s.judging.id, GenerationID: record.GenerationID, SpeechPaused: paused}})
}

// current は、判定や話す内容が今のターンのもので、まだ世代が進んでいないかを返す。
func (s *stage) current(t *turn) bool {
	return t != nil && t == s.turn && (t.generation == 0 || s.cfg.Generation.IsCurrent(t.generation))
}

func (s *stage) decided(ctx context.Context, d types.Decision) {
	t := s.judging
	if t == nil || t.id != d.TurnID {
		return
	}
	s.judging = nil
	if d.Choice != types.DecisionRespond && d.Choice != types.DecisionDelegate {
		// もう少し聞く・応答しない。進めているターンは続け、止めていた読み上げを再開する。作らせた候補は使わない。
		delete(s.candidates, t.utterance)
		s.cfg.Pause.Resume()
		s.release(ctx)
		return
	}
	// 割り込みとして扱う。世代を進めて、止めていた読み上げと前のターンを捨て、この発話のターンに切り替える。
	// たまっていた古い世代の音声は世代のフィルタが捨てるので、再開してよい。
	// ためているターンの外の応答依頼は、新しいターンが終わってから流すので、endTurn は使わない。
	if s.turn != nil {
		delete(s.candidates, s.turn.utterance)
	}
	t.generation = s.cfg.Generation.Next()
	if c := s.candidates[t.utterance]; c != nil {
		c.generation = t.generation
	}
	s.turn = t
	s.emit(ctx, types.EventGenerationChanged{GenerationChanged: types.GenerationChanged{GenerationID: t.generation}})
	s.cfg.Pause.Resume()
	switch d.Choice {
	case types.DecisionRespond:
		t.waiting = types.CandidateRespond
		s.proceed(ctx, t)
	case types.DecisionDelegate:
		t.brainRequest = uuid.NewString()
		s.expectBrainReply(t.brainRequest)
		s.emit(ctx, types.EventBrainRequest{BrainRequest: types.BrainRequest{RequestID: t.brainRequest, GenerationID: t.generation, Input: t.input}})
		// 頭脳AIが考えている間の沈黙を、一次応答で埋める。頭脳AIの話す内容は、この応答の後に並ぶ。
		t.waiting = types.CandidateFirst
		s.proceed(ctx, t)
	}
}

// proceed は、判定で決めた候補ができあがっていれば話させ、ターンを進める。
// 一次応答を作れない、または20文字を超えたときは定型文を使う。そのまま返す応答だけは判定のあとに作り直す。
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
		req.Text = firstResponseFallback
	} else {
		req.Notice = respondNotice
	}
	if t.waiting == types.CandidateRespond && c != nil && c.handoff {
		// 選んだ候補の返答だけを先に話す。ほかの候補を読み上げたり、同じ応答を作り直したりしない。
		if reply := c.texts[types.CandidateRespond]; reply != "" {
			s.emit(ctx, types.EventResponseRequest{ResponseRequest: types.ResponseRequest{GenerationID: t.generation, Text: reply}})
		}
		t.waiting, t.firstSpoken = "", true
		t.brainRequest = uuid.NewString()
		s.expectBrainReply(t.brainRequest)
		s.emit(ctx, types.EventBrainRequest{BrainRequest: types.BrainRequest{RequestID: t.brainRequest, GenerationID: t.generation, Input: t.input,
			RealtimeHandoff: &types.RealtimeHandoff{SpokenReply: c.texts[types.CandidateRespond]}}})
		return
	}
	if t.waiting == types.CandidateFirst && (strings.TrimSpace(req.Text) == "" || utf8.RuneCountInString(req.Text) > 20) {
		req.Text = firstResponseFallback
	}
	s.emit(ctx, types.EventResponseRequest{ResponseRequest: req})
	if t.waiting == types.CandidateRespond {
		s.endTurn(ctx)
		return
	}
	t.waiting = ""
	t.firstSpoken = true
	// 頭脳AIの答えが一次応答より先に届いていたら、ここで続けて話させる。
	if t.answer != nil {
		s.emit(ctx, types.EventResponseRequest{ResponseRequest: *t.answer})
		s.endTurn(ctx)
	}
}

// brainSaid は頭脳AIの話す内容を伝えさせる。今のターンで任せた依頼の最初の答えならターンの中、それ以外はターンの外の発話として扱う。
func (s *stage) brainSaid(ctx context.Context, record types.ConversationRecord) {
	requestID, _ := record.Metadata[types.BrainRequestMetadataKey].(string)
	t := s.turn
	// 無応答の判断と名前付きの返答は読み上げない。自分のターンなら待機を終える。
	noReply, _ := record.Metadata[types.BrainNoReplyMetadataKey].(bool)
	if s.silence.requestID != "" && requestID == s.silence.requestID {
		s.finishSilence(ctx, record, noReply)
		return
	}
	if noReply || record.Recipient != "" {
		if requestID != "" && requestID == s.silence.expected {
			s.cancelSilence()
		}
		if t != nil && t.brainRequest == requestID {
			s.endTurn(ctx)
		}
		return
	}
	if t != nil && t.brainRequest != "" && t.brainRequest == requestID {
		// ユーザーが話し足していたら、古い答えは伝えない。
		if !s.current(t) {
			s.endTurn(ctx)
			return
		}
		answer := types.ResponseRequest{GenerationID: t.generation, Text: record.Text, Reference: record.Reference,
			PlaybackReplyID: s.trackPlayback(requestID, record)}
		// 一次応答の候補がまだできあがっていなければ、一次応答を話させるまで答えを持っておく。
		if !t.firstSpoken {
			t.answer = &answer
			return
		}
		s.emit(ctx, types.EventResponseRequest{ResponseRequest: answer})
		s.endTurn(ctx)
		return
	}
	// ユーザーの発話から任せた依頼（世代つき）の答えなのに、今のターンのものでなければ、ユーザーが話し足してターンが置き換わったあとに届いた古い答え。伝えない。
	if record.GenerationID != 0 {
		return
	}
	// ターンの外の発話（後から届いた結果への対応など）は、ユーザーが話しても捨てない。ターンの途中や判定待ちの間なら、終わるまでためておく。
	wake, _ := record.Metadata[types.WakeMetadataKey].(bool)
	req := types.ResponseRequest{Text: record.Text, Reference: record.Reference, NewGeneration: true, Wake: wake,
		PlaybackReplyID: s.trackPlayback(requestID, record)}
	if s.turn != nil || s.judging != nil {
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
	s.release(ctx)
}

// release は、進めているターンも判定待ちの発話もなければ、ためていたターンの外の応答依頼を流す。
func (s *stage) release(ctx context.Context) {
	if s.turn != nil || s.judging != nil {
		return
	}
	held := s.held
	s.held = nil
	for _, req := range held {
		s.emit(ctx, types.EventResponseRequest{ResponseRequest: req})
	}
}
