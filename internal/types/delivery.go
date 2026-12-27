package types

import (
	"context"
	"encoding/json"
	"fmt"
)

const MaxDeliveryContextBytes = 16 * 1024

// SilenceDeliveryContextKey は、無音への応答から起動した処理の通知を、会話の材料としてだけ残すための印。
const SilenceDeliveryContextKey = "silence_followup"

// ValidateDeliveryContext は本体で解釈する通知contextを検証する。未知の項目は保持する。
func ValidateDeliveryContext(raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	if len(raw) > MaxDeliveryContextBytes {
		return fmt.Errorf("contextは16KiB以内で指定してください")
	}
	var value map[string]json.RawMessage
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return fmt.Errorf("contextはJSONオブジェクトで指定してください")
	}
	if delivery, ok := value["delivery"]; ok {
		var mode string
		if json.Unmarshal(delivery, &mode) != nil || mode != "history_only" {
			return fmt.Errorf("未対応のdeliveryです")
		}
	}
	return nil
}

// HistoryOnly は通知を履歴に記録するだけかを返す。受信境界で検証してから使う。
func HistoryOnly(raw json.RawMessage) bool {
	var value struct {
		Delivery string `json:"delivery"`
	}
	return json.Unmarshal(raw, &value) == nil && value.Delivery == "history_only"
}

// ExternalInput は、会話の外から届いた入力を、記録係（conversationrecorder）へ渡す形にする。
// deliveryContext はツールの実行や agent-bridge が運ぶ通知の context（JSON）。
// history_only なら情報追加だけ、それ以外は応答も依頼する。
func ExternalInput(record ConversationInput, deliveryContext json.RawMessage) ConversationInput {
	var control struct {
		Silence bool `json:"silence_followup"`
	}
	_ = json.Unmarshal(deliveryContext, &control)
	record.External = true
	return record.WithFlags(ConversationFlags{ModelShouldRespond: !control.Silence && !HistoryOnly(deliveryContext)})
}

type deliveryReplyToKey struct{}
type deliveryBrainTierKey struct{}

// WithDeliveryBrainTier は保存する会話記録とは別に、今回の頭脳AIへの依頼の難易度を運ぶ。
func WithDeliveryBrainTier(ctx context.Context, tier BrainTier) context.Context {
	return context.WithValue(ctx, deliveryBrainTierKey{}, tier)
}
func DeliveryBrainTier(ctx context.Context) BrainTier {
	tier, _ := ctx.Value(deliveryBrainTierKey{}).(BrainTier)
	return tier
}

type scheduleMetadataKey struct{}

// WithDeliveryReplyTo は通知元が引き継いだ返答先を Gateway まで運ぶ。
func WithDeliveryReplyTo(ctx context.Context, raw json.RawMessage) context.Context {
	var control struct {
		ReplyTo string `json:"reply_to"`
	}
	_ = json.Unmarshal(raw, &control)
	return context.WithValue(ctx, deliveryReplyToKey{}, control.ReplyTo)
}

func DeliveryReplyTo(ctx context.Context) string {
	replyTo, _ := ctx.Value(deliveryReplyToKey{}).(string)
	return replyTo
}

// WithScheduleMetadata は購読スクリプトへのデータを Gateway まで運ぶ。
func WithScheduleMetadata(ctx context.Context, metadata map[string]any) context.Context {
	return context.WithValue(ctx, scheduleMetadataKey{}, metadata)
}

func ScheduleMetadata(ctx context.Context) map[string]any {
	metadata, _ := ctx.Value(scheduleMetadataKey{}).(map[string]any)
	return metadata
}

// OutputError は、ツールの出力（JSON）の error を、記録の Error に入れる文字列にする。
// error がない、または null なら空を返す。
func OutputError(output string) string {
	var value struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal([]byte(output), &value) != nil || len(value.Error) == 0 || string(value.Error) == "null" {
		return ""
	}
	var text string
	if json.Unmarshal(value.Error, &text) == nil {
		return text
	}
	return string(value.Error)
}
