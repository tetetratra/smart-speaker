// Package conversationrecorder は会話の記録を保存して配る。記録は realtime・頭脳AI・gateway・予約ジョブから、イベントとして届く。
// 保存した記録（EventConversationInput）は、すべて会話の流れ（conversationflow）と予約ジョブのコンポーネントへ流す。
// どう応答させるかは会話の流れが決め、予約ジョブ側は購読可能な記録だけを扱う。
package conversationrecorder

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type Config struct {
	History *conversationhistory.Store
	// OnIdle は会話が IdleTimeout 途切れたときに、会話の時計（conversationclock）から呼ばれる。
	// まだ応答に使っていない外部記録のIDを渡す。
	OnIdle      func(context.Context, map[string]bool)
	IdleTimeout time.Duration
}

type stage struct {
	node    *graph.Stage
	cfg     Config
	history *conversationhistory.Store
	seen    map[string]bool
	// unused は、まだ応答に使っていない外部記録のID。会話の時計からも読むので mu で守る。
	mu     sync.Mutex
	unused map[string]bool
}

// NewStage は記録係を作る。idle は、会話が途切れたら古い履歴をメモリ化させる処理で、会話の時計に渡す。
func NewStage(cfg Config) (node *graph.Stage, idle IdleAction) {
	s := &stage{cfg: cfg, history: cfg.History, seen: map[string]bool{}, unused: map[string]bool{}}
	s.node = &graph.Stage{Name: "conversationrecorder", Upstream: make(chan types.Event), Downstream: make(chan types.Event), Run: s.run, CloseFn: func() error { return nil }}
	return s.node, IdleAction{s: s}
}

// IdleAction は、会話が IdleTimeout 途切れたら、まだ応答に使っていない外部記録を除いて古い履歴をメモリ化させる処理。
type IdleAction struct{ s *stage }

func (a IdleAction) After() time.Duration { return a.s.cfg.IdleTimeout }
func (a IdleAction) Run(ctx context.Context) {
	if a.s.cfg.OnIdle == nil {
		return
	}
	a.s.mu.Lock()
	keep := make(map[string]bool, len(a.s.unused))
	for id := range a.s.unused {
		keep[id] = true
	}
	a.s.mu.Unlock()
	a.s.cfg.OnIdle(ctx, keep)
}

func (s *stage) emit(ctx context.Context, e types.Event) {
	select {
	case s.node.Downstream <- e:
	case <-ctx.Done():
	}
}

func (s *stage) run(ctx context.Context) {
	defer close(s.node.Downstream)
	// 外からの入力も gateway からイベントとして届くので、グラフのイベントを届いた順に処理するだけでよい。
	for {
		e, ok := s.node.Receive(ctx)
		if !ok {
			return
		}
		s.handle(ctx, e)
	}
}

func (s *stage) handle(ctx context.Context, e types.Event) {
	switch e := e.(type) {
	case types.EventConversationInput:
		input := e.ConversationInput
		if input.ModelAlreadyKnows {
			// 会話の流れがユーザーの発話や頭脳AIの話す内容を見て次を決めるので、保存したあとで流す。
			s.save(ctx, input)
			s.emit(ctx, types.EventConversationInput{ConversationInput: input})
			return
		}
		if input.Record.ID == "" {
			input.Record.ID = "input/" + uuid.NewString()
		}
		if s.seen[input.Record.ID] {
			return
		}
		s.seen[input.Record.ID] = true
		if input.Record.CreatedAt.IsZero() {
			input.Record.CreatedAt = time.Now()
		}
		s.save(ctx, input)
		s.mu.Lock()
		s.unused[input.Record.ID] = true
		s.mu.Unlock()
		s.emit(ctx, types.EventConversationInput{ConversationInput: input})
	case types.EventConversationRecordsUsed:
		s.mu.Lock()
		for _, id := range e.IDs {
			delete(s.unused, id)
		}
		s.mu.Unlock()
	}
}

// 保存に失敗しても会話は続けられるので、記録はメモリ上に残してログだけ出す。
// UserAlreadyKnows が立っていない記録は、保存したあとで画面へ送る。どこに出すか（チャット欄・ホワイトボード）は画面が決める。
func (s *stage) save(ctx context.Context, input types.ConversationInput) {
	if err := s.history.Append(input.Record); err != nil {
		log.Printf("会話の記録: 会話履歴の保存: %v", err)
	}
	if !input.UserAlreadyKnows {
		s.emit(ctx, types.EventConversationRecordAdded{ConversationRecord: input.Record})
	}
}
