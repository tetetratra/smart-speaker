package execution

import (
	"context"
	"encoding/json"
	"fmt"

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

// CompletionDelivery は呼び出し時の送り先を、会話ターンより長く動く処理に渡す。
func CompletionDelivery(ctx context.Context, deliver InputDelivery) func(context.Context, types.ConversationInput) error {
	destination := DeliveryContext(ctx)
	return func(appCtx context.Context, record types.ConversationInput) error {
		return deliver(types.WithDeliveryReplyTo(appCtx, destination), types.ExternalInput(record, destination))
	}
}

// 途中の返答は依頼の実行中にだけ許される。ツール実行器の通常のcontextで渡す。
type interimReplyKey struct{}
type InterimReply func(string) error

func WithInterimReply(ctx context.Context, reply InterimReply) context.Context {
	return context.WithValue(ctx, interimReplyKey{}, reply)
}

func DeliverInterimReply(ctx context.Context, text string) error {
	reply, ok := ctx.Value(interimReplyKey{}).(InterimReply)
	if !ok || reply == nil {
		return fmt.Errorf("途中の返答を送れるユーザーへの依頼ではありません")
	}
	return reply(text)
}

// UserInitiated は、本人の直接の会話・手動実行にだけ許可するツールの実行条件。
// スケジュール、外部AI、無音追い発話などからは設定しない。
type userInitiatedKey struct{}
type userInitiated struct{ done <-chan struct{} }

func WithUserInitiated(ctx context.Context, done ...<-chan struct{}) context.Context {
	value := userInitiated{}
	if len(done) > 0 {
		value.done = done[0]
	}
	return context.WithValue(ctx, userInitiatedKey{}, value)
}

// UserInitiatedContext は本人の依頼中だけツールを実行できるcontextを返す。
// 音声会話の世代が終わった場合も、途中の取得を取りやめる。
func UserInitiatedContext(ctx context.Context) (context.Context, context.CancelFunc, bool) {
	value, ok := ctx.Value(userInitiatedKey{}).(userInitiated)
	if !ok {
		return ctx, func() {}, false
	}
	child, cancel := context.WithCancel(ctx)
	if value.done != nil {
		select {
		case <-value.done:
			cancel()
			return child, cancel, false
		default:
		}
		go func() {
			select {
			case <-value.done:
				cancel()
			case <-child.Done():
			}
		}()
	}
	return child, cancel, child.Err() == nil
}
