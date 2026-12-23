// Package screenoperation は、画面から手作業で行った操作を会話へ記録する。
// 状態の購読や AI ツールからは呼ばず、操作を受け付けた経路からだけ呼ぶ。
package screenoperation

import (
	"context"
	"log"
	"time"

	"github.com/tetetratra/smart-speaker/internal/types"
)

const Source = "screen_operation"

// Recorder は既存の gateway を通して操作を届ける。nil は記録先を持たないテストなどで使う。
type Recorder func(context.Context, string, string)

func New(deliver func(context.Context, types.ConversationInput) error) Recorder {
	if deliver == nil {
		return nil
	}
	return func(ctx context.Context, title, text string) {
		// 応答・割り込みを起こさず、履歴を保存して次の会話の判断材料にする。
		input := types.ConversationInput{
			Role: types.RoleSystem, Source: Source, Title: title, CreatedAt: time.Now(), Record: types.ConversationRecord{Text: "画面操作で" + text}, ConversationFlags: types.ConversationFlags{UserAlreadyKnows: true, RetainTitleOnly: true}}
		if err := deliver(ctx, input); err != nil {
			log.Printf("画面操作: 記録を届けられません: %v", err)
		}
	}
}

func (r Recorder) Record(ctx context.Context, title, text string) {
	if r != nil {
		r(ctx, title, text)
	}
}
