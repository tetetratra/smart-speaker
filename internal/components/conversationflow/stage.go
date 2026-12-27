// Package conversationflow は、会話AIの返答を読み上げに渡し、必要な依頼を頭脳AIに任せる。
// 文字入力や外部通知のうち応答を求めるものも、既存どおり頭脳AIへ送る。
// 新しい音声への応答が必要なときは再生中の発話を中断し、返答が不要なときはそのまま再開する。
package conversationflow

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type Config struct {
	Usage      *aiusage.Store
	Generation *generation.Store
	Pause      *playbackpause.Store
	Display    *display.Store
}

// turn は、ユーザーの発話を頭脳AIに任せ、最初の返答を待っている間だけ持つ。
type turn struct {
	generation    types.GenerationID
	brainRequest  string
	voiceRecordID string
}

type stage struct {
	node *graph.Stage
	cfg  Config
	turn *turn
	// held は、頭脳AIの返答を待っている間に届いた、別の依頼からの読み上げを保持する。
	held    []types.ResponseRequest
	silence silenceState
	// 記録係が同じ発話を返すまで、一次返答と委譲判断を発話の ID で保持する。
	voiceDecisions map[string]types.EventVoiceDecision
	deliveries     map[string]types.EventConversationDelivery
	brainDecisions map[string]types.EventBrainDecision
}

func NewStage(cfg Config) (*graph.Stage, error) {
	if cfg.Generation == nil {
		return nil, fmt.Errorf("conversationflow: 世代のStoreが必要")
	}
	if cfg.Pause == nil {
		return nil, fmt.Errorf("conversationflow: 一時停止のStoreが必要")
	}
	s := &stage{cfg: cfg, deliveries: make(map[string]types.EventConversationDelivery),
		brainDecisions: make(map[string]types.EventBrainDecision)}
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
		s.record(ctx, e.ConversationInput, e.Tier)
	case types.EventConversationDelivery:
		if e.Subscribable || e.ReplyTo != "" && e.ModelShouldRespond {
			s.deliveries[e.ID] = e
		}
		s.emit(ctx, types.EventConversationInput{ConversationInput: e.ConversationInput, Tier: e.Tier})
	case types.EventBrainDecision:
		s.brainDecisions[e.Record.ID] = e
		s.emit(ctx, types.EventConversationInput{ConversationInput: e.Record})
	case types.EventVoiceDecision:
		if s.voiceDecisions == nil {
			s.voiceDecisions = make(map[string]types.EventVoiceDecision)
		}
		s.voiceDecisions[e.Record.ID] = e
		s.emit(ctx, types.EventConversationInput{ConversationInput: e.Record})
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

func (s *stage) record(ctx context.Context, input types.ConversationInput, tier types.BrainTier) {
	record := input
	delivery := s.deliveries[record.ID]
	delete(s.deliveries, record.ID)
	if record.Subscribable {
		s.emit(ctx, types.EventScheduleTrigger{Source: record.Source, Title: record.Title,
			Text: record.TextRecord().Text, CreatedAt: record.CreatedAt, Metadata: delivery.ScheduleMetadata})
	}
	if decision, ok := s.brainDecisions[record.ID]; ok {
		delete(s.brainDecisions, record.ID)
		s.brainSaid(ctx, decision)
		return
	}
	if record.Source == types.TextInputSource && record.Role == types.RoleUserPost {
		s.cancelSilence()
	}
	switch {
	case !input.ModelAlreadyKnows && input.ModelShouldRespond:
		// 文字入力や、後から届いた結果・知らせへの対応は、頭脳AIが会話の履歴を読んで考える。
		request := types.BrainRequest{RequestID: uuid.NewString(), Input: &record, DeliveryReplyTo: delivery.ReplyTo, Tier: tier,
			Wake: record.Source == "remind" || record.Source == types.TextInputSource}
		// 名前付きの相手へ返す依頼は、再生中の会話やその無音待ちを置き換えない。
		if request.ReplyTo() == "" {
			s.expectBrainReply(request.RequestID)
		}
		s.emit(ctx, types.EventBrainRequest{BrainRequest: request})
	default:
		if result, ok := s.voiceDecisions[record.ID]; ok {
			delete(s.voiceDecisions, record.ID)
			s.voiceReplied(ctx, record, result)
		}
	}
}

// voiceReplied は、記録係が書き起こしを保存してから、同じ応答で返った文章と委譲判断を使う。
func (s *stage) voiceReplied(ctx context.Context, input types.ConversationInput, reply types.EventVoiceDecision) {
	delegated := false
	defer func() {
		if !delegated && (reply.Reply != "" || reply.DelegateToBrain) {
			s.emit(ctx, types.EventVoiceTurnSettled{RecordID: input.ID})
		}
	}()
	if reply.Context.Err() != nil || !s.cfg.Generation.IsCurrent(reply.GenerationID) {
		return
	}
	if reply.Reply == "" && !reply.DelegateToBrain {
		// 相槌や独り言では世代を進めず、止めていた読み上げや用意中の頭脳AIの答えを捨てない。
		s.cfg.Pause.Resume()
		return
	}
	s.cancelSilence()
	gen := s.cfg.Generation.Next()
	s.turn = nil
	s.emit(ctx, types.EventGenerationChanged{GenerationChanged: types.GenerationChanged{GenerationID: gen}})
	s.cfg.Pause.Resume()
	s.emit(ctx, types.EventConversationActive{Source: "voice", RecordID: input.ID})

	if reply.Reply != "" {
		s.emit(ctx, types.EventResponseRequest{ResponseRequest: types.ResponseRequest{ResponseAuthor: types.ResponseAuthorRealtime, GenerationID: gen, Text: reply.Reply, UsageReplyID: input.ID}})
	}
	if !reply.DelegateToBrain {
		s.release(ctx)
		return
	}
	id := uuid.NewString()
	delegated = true
	s.turn = &turn{generation: gen, brainRequest: id, voiceRecordID: input.ID}
	s.expectBrainReply(id)
	s.emit(ctx, types.EventBrainRequest{BrainRequest: types.BrainRequest{
		RequestID: id, GenerationID: gen, Input: &input, Tier: reply.Tier,
		RealtimeHandoff: &types.RealtimeHandoff{SpokenReply: reply.Reply},
	}})
}

// brainSaid は頭脳AIの話す内容を伝えさせる。今のターンで任せた依頼の最初の答えならターンの中、それ以外はターンの外の発話として扱う。
func (s *stage) brainSaid(ctx context.Context, decision types.EventBrainDecision) {
	record, requestID := decision.Record, decision.RequestID
	t := s.turn
	// 無応答の判断と名前付きの返答は読み上げない。自分のターンなら待機を終える。
	noReply := decision.NoReply
	if s.silence.requestID != "" && requestID == s.silence.requestID {
		s.finishSilence(ctx, decision)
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
		if !s.cfg.Generation.IsCurrent(t.generation) {
			s.endTurn(ctx)
			return
		}
		answer := types.ResponseRequest{ResponseAuthor: types.ResponseAuthorBrain, UsageReplyID: record.ID, GenerationID: t.generation, Text: record.TextRecord().Text, Reference: decision.Reference,
			PlaybackReplyID: s.trackPlayback(decision)}
		s.emit(ctx, types.EventResponseRequest{ResponseRequest: answer})
		if !decision.Interim {
			s.endTurn(ctx)
		}
		return
	}
	// ユーザーの発話から任せた依頼（世代つき）の答えなのに、今のターンのものでなければ、ユーザーが話し足してターンが置き換わったあとに届いた古い答え。伝えない。
	if decision.GenerationID != 0 {
		return
	}
	// ターンの外の発話（後から届いた結果への対応など）は、ユーザーが話しても捨てない。頭脳AIの返答待ちなら、終わるまでためておく。
	req := types.ResponseRequest{ResponseAuthor: types.ResponseAuthorBrain, UsageReplyID: record.ID, UsageInputID: decision.UsageInputID, UsageSource: decision.UsageSource, Text: record.TextRecord().Text, Reference: decision.Reference, NewGeneration: true, Wake: decision.Wake,
		PlaybackReplyID: s.trackPlayback(decision)}
	if s.turn != nil {
		s.held = append(s.held, req)
		return
	}
	s.emit(ctx, types.EventResponseRequest{ResponseRequest: req})
}

// endTurn は頭脳AIの返答待ちを終え、ためていた応答依頼を流す。
func (s *stage) endTurn(ctx context.Context) {
	s.emit(ctx, types.EventVoiceTurnSettled{RecordID: s.turn.voiceRecordID})
	s.turn = nil
	s.release(ctx)
}

// release は、頭脳AIの返答待ちでなければ、ためていたターンの外の応答依頼を流す。
func (s *stage) release(ctx context.Context) {
	if s.turn != nil {
		return
	}
	held := s.held
	s.held = nil
	for _, req := range held {
		s.emit(ctx, types.EventResponseRequest{ResponseRequest: req})
	}
}
