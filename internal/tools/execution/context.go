package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/tetetratra/smart-speaker/internal/types"
)

type deliveryContextKey struct{}

// WithDeliveryContext は呼び出し固有の通知contextを複製して保持する。
func WithDeliveryContext(ctx context.Context, raw json.RawMessage) context.Context {
	return context.WithValue(ctx, deliveryContextKey{}, append(json.RawMessage(nil), raw...))
}

// DeliveryContext は後続通知へ引き継ぐcontextの複製を返す。
func DeliveryContext(ctx context.Context) json.RawMessage {
	raw, _ := ctx.Value(deliveryContextKey{}).(json.RawMessage)
	return append(json.RawMessage(nil), raw...)
}

type inputDeliveryKey struct{}
type InputDelivery func(context.Context, types.ConversationInput) error

// WithInputDelivery は対応依頼を先行する実行記録と同じ待機列へ送るために使う。
func WithInputDelivery(ctx context.Context, deliver InputDelivery) context.Context {
	return context.WithValue(ctx, inputDeliveryKey{}, deliver)
}
func DeliverInput(ctx context.Context, fallback InputDelivery, input types.ConversationInput) error {
	deliver, ok := ctx.Value(inputDeliveryKey{}).(InputDelivery)
	if !ok {
		deliver = fallback
	}
	if deliver == nil {
		return fmt.Errorf("通知の送信経路がありません")
	}
	return deliver(ctx, input)
}

type startedAtKey struct{}

// CompletionDelivery は呼び出し時の送り先と開始時刻を、会話ターンより長く動く処理に渡す。
func CompletionDelivery(ctx context.Context, deliver InputDelivery) func(context.Context, types.ConversationInput) error {
	startedAt, _ := ctx.Value(startedAtKey{}).(time.Time)
	destination := DeliveryContext(ctx)
	return func(appCtx context.Context, record types.ConversationInput) error {
		if text, ok := record.Record.(types.ConversationRecord); ok {
			text.StartedAt = startedAt
			record.Record = text
		}
		return deliver(appCtx, types.ExternalInput(record, destination))
	}
}
