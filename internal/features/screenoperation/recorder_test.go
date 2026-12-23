package screenoperation

import (
	"context"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestRecordAddsContextWithoutRequestingResponse(t *testing.T) {
	var got types.ConversationInput
	recorder := New(func(_ context.Context, input types.ConversationInput) error { got = input; return nil })
	recorder.Record(context.Background(), "音量変更", "再生音量を最大にした。")
	if got.Role != types.RoleSystem || got.Source != Source || got.Title != "音量変更" || got.TextRecord().Text != "画面操作で再生音量を最大にした。" || got.CreatedAt.IsZero() {
		t.Fatal(got)
	}
	if got.ModelAlreadyKnows || got.ModelShouldRespond || !got.UserAlreadyKnows || got.Subscribable {
		t.Fatal("情報を追加するがユーザー向け通知はしない記録ではありません", got)
	}
}
