package historyimage_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/features/historyimage"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestOnlyRecordedImageIsReattachedThroughRespondingInput(t *testing.T) {
	dir := t.TempDir()
	h, err := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	images, err := h.SaveImages([]types.PreparedConversationImage{
		{Data: []byte("archived"), MediaType: "image/png"}, {Data: []byte("orphan"), MediaType: "image/png"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Append(types.ConversationRecord{ID: "record", Images: images[:1]}); err != nil {
		t.Fatal(err)
	}
	if err := h.ArchivePrefix(h.Snapshot()); err != nil {
		t.Fatal(err)
	}
	var inputs []types.ConversationInput
	tool := historyimage.Tool{History: h, Deliver: func(_ context.Context, in types.ConversationInput) error {
		inputs = append(inputs, in)
		return h.Append(in.Record)
	}}
	ctx := execution.WithDeliveryContext(t.Context(), json.RawMessage(`{"reply_to":"質問した相手"}`))
	args := map[string]any{"image_id": images[0].ID}
	for _, bad := range []map[string]any{
		{"image_id": "not-a-uuid"}, {"image_id": uuid.NewString()}, {"image_id": images[1].ID},
		{"image_id": images[0].ID, "extra": true},
	} {
		if _, err := tool.Run(ctx, bad); err == nil || len(inputs) != 0 {
			t.Fatal("拒否されたIDで添付が発行されました")
		}
	}
	for _, raw := range []string{`{"delivery":"history_only"}`, `{"silence_followup":true}`} {
		if _, err := tool.Run(execution.WithDeliveryContext(ctx, json.RawMessage(raw)), args); err == nil || len(inputs) != 0 {
			t.Fatal("応答しない呼出元から応答が発火しました")
		}
	}
	if output, err := tool.Run(ctx, args); err != nil || len(output) != 1 || output["accepted"] != true || len(inputs) != 1 {
		t.Fatal(output, err)
	}
	in := inputs[0]
	if len(in.Record.Images) != 1 || !in.ModelShouldRespond || in.Record.Role != types.RoleBackground || (types.BrainRequest{Input: &in.Record}).ReplyTo() != "質問した相手" {
		t.Fatal(in)
	}
	if _, _, err := h.Image(images[0].ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("元の退避済みIDを画面に再公開しています")
	}
	newID := in.Record.Images[0].ID
	if data, media, err := h.Image(newID); err != nil || media != "image/png" || !bytes.Equal(data, []byte("archived")) {
		t.Fatal("新しい添付が見つかりません", err)
	}
	tool.Deliver = func(context.Context, types.ConversationInput) error { return errors.New("送信失敗") }
	if _, err := tool.Run(ctx, args); err == nil {
		t.Fatal("配送に失敗したのに成功しました")
	}
	files, err := os.ReadDir(filepath.Join(dir, "conversation-images"))
	if err != nil || len(files) != 3 {
		t.Fatal("失敗した添付のコピーが残っています", err)
	}
}
