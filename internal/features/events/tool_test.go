package events

import (
	"context"
	"errors"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/types"
)

func eventArgs(respond bool) map[string]any {
	return map[string]any{"title": "会議通知: 開始5分前", "text": "会議開始5分前です", "metadata": `{"kind":"meeting_before_start","minutes":5}`, "model_should_respond": respond}
}

func TestPublishEvent(t *testing.T) {
	for _, respond := range []bool{false, true} {
		t.Run(map[bool]string{false: "情報追加", true: "対応依頼"}[respond], func(t *testing.T) {
			var got types.ConversationInput
			var metadata map[string]any
			tool := &Tool{Deliver: func(ctx context.Context, input types.ConversationInput) error {
				got = input
				metadata = types.ScheduleMetadata(ctx)
				return nil
			}}
			result, err := tool.Run(context.Background(), eventArgs(respond))
			if err != nil || result["accepted"] != true {
				t.Fatalf("受付失敗: %v %v", result, err)
			}
			if got.ModelShouldRespond != respond || !got.Subscribable || got.ModelAlreadyKnows || got.UserAlreadyKnows {
				t.Fatalf("入力の制御が不正: %#v", got)
			}
			r := got
			if r.Source != Source || r.Role != types.RoleSystem || !r.External || !got.RetainTitleOnly || r.Title != "会議通知: 開始5分前" || r.TextRecord().Text != "会議開始5分前です" || metadata["kind"] != "meeting_before_start" || metadata["minutes"] != float64(5) {
				t.Fatalf("記録の内容が不正: %#v", r)
			}
		})
	}
}

func TestRejectInvalidEventBeforeDelivery(t *testing.T) {
	for _, tc := range []struct {
		name  string
		key   string
		value any
	}{
		{"空の本文", "text", " \n"},
		{"本文の型", "text", 123},
		{"対応依頼の欠落", "model_should_respond", nil},
		{"対応依頼の型", "model_should_respond", "true"},
		{"データの構文", "metadata", "{"},
		{"データの配列", "metadata", "[]"},
		{"データのnull", "metadata", "null"},
		{"データの型", "metadata", map[string]any{}},
		{"未知の引数", "source", "user_location"},
		{"購読の指定", "subscribable", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool := &Tool{Deliver: func(context.Context, types.ConversationInput) error {
				t.Fatal("不正なイベントが発行されました")
				return nil
			}}
			args := eventArgs(false)
			args[tc.key] = tc.value
			if _, err := tool.Run(context.Background(), args); err == nil {
				t.Fatal("不正な引数が受理されました")
			}
		})
	}
}

func TestPublishEventReturnsDeliveryError(t *testing.T) {
	want := errors.New("受付失敗")
	tool := &Tool{Deliver: func(context.Context, types.ConversationInput) error { return want }}
	result, err := tool.Run(context.Background(), eventArgs(true))
	if !errors.Is(err, want) || result != nil {
		t.Fatalf("受付失敗が返りません: %v %v", result, err)
	}
}
