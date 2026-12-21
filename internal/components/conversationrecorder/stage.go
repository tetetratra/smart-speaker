// Package conversationrecorder は会話の記録を保存して配る。記録は realtime・頭脳AI・gateway・スケジュールから、イベントとして届く。
// 保存した記録（EventConversationInput）は、すべて会話の流れ（conversationflow）とスケジュールのコンポーネントへ流す。
// どう応答させるかは会話の流れが決め、スケジュール側は購読可能な記録だけを扱う。
package conversationrecorder

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type Config struct {
	Usage   *aiusage.Store
	History *conversationhistory.Store
}

type stage struct {
	node    *graph.Stage
	cfg     Config
	history *conversationhistory.Store
	seen    map[string]bool
}

func NewStage(cfg Config) *graph.Stage {
	s := &stage{cfg: cfg, history: cfg.History, seen: map[string]bool{}}
	s.node = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), Run: s.run, CloseFn: func() error { return nil }}
	return s.node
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
		if input.ID == "" {
			input.ID = "input/" + uuid.NewString()
		}
		if s.seen[input.ID] {
			return
		}
		s.seen[input.ID] = true
		if input.CreatedAt.IsZero() {
			input.CreatedAt = time.Now()
		}
		s.save(ctx, input)
		s.emit(ctx, types.EventConversationInput{ConversationInput: input})
	}
}

// 保存に失敗しても会話は続けられるので、記録はメモリ上に残してログだけ出す。
// 全記録を画面へ送り、ホワイトボードへの表示は UserAlreadyKnows を使って画面側で決める。
func (s *stage) save(ctx context.Context, input types.ConversationInput) {
	record := input
	text := record.TextRecord()

	log.Printf("会話の記録: %s", recordSummary(record))
	currentStartID, err := s.history.AppendToConversation(input)
	if err != nil {
		log.Printf("会話の記録: 会話履歴の保存: %v", err)
	}
	if record.Source == types.TextInputSource && record.Role == types.RoleUserPost && !record.External {
		images := 0
		if _, ok := record.Record.(types.ConversationMediaRecord); ok {
			images = 1
		}
		s.cfg.Usage.Input(record.ID, strings.TrimSpace(text.Text) != "", images, record.CreatedAt)
	}
	s.emit(ctx, types.EventConversationRecordAdded{ConversationInput: record, CurrentConversationStartID: currentStartID})
}

// recordSummary は、会話の流れを後から追えるよう、ログに出す記録の要約を返す。ツールの結果などは長いので、本文は先頭だけ出す。
func recordSummary(record types.ConversationInput) string {
	text := []rune(record.TextRecord().Text)
	head := string(text)
	if len(text) > summaryChars {
		head = string(text[:summaryChars]) + "…"
	}
	return fmt.Sprintf("role=%s source=%s generation=%d text=%q chars=%d", record.Role, record.Source, record.TextRecord().GenerationID, head, len(text))
}

const summaryChars = 40
