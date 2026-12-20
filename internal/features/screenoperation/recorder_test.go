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
	if got.Record.Role != types.RoleSystem || got.Record.Source != Source || got.Record.Title != "音量変更" || got.Record.Text != "画面操作で再生音量を最大にした。" || got.Record.CreatedAt.IsZero() {
		t.Fatal(got)
	}
	if got.ModelAlreadyKnows || got.Record.RequestsBrain() || !got.Record.ShowsOnWhiteboard() || got.Subscribable {
		t.Fatal("情報を追加して画面に表示するだけの記録ではありません", got)
	}
}
