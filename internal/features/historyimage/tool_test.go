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
		{Data: []byte("archived"), MediaType: "image/png"}, {Data: []byte("orphan"), MediaType: "image/png"}, {Data: []byte("missing"), MediaType: "image/png"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, ind := range []int{0, 2} {
		if err := h.Append(types.ConversationInput{ID: uuid.NewString(), Record: images[ind]}); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.ArchivePrefix(h.Snapshot()); err != nil {
		t.Fatal(err)
	}
	if err := h.DiscardImages(images[2:]); err != nil {
		t.Fatal(err)
	}
	var inputs []types.ConversationInput
	var replyTo string
	tool := historyimage.Tool{History: h, Deliver: func(ctx context.Context, in types.ConversationInput) error {
		replyTo = types.DeliveryReplyTo(ctx)
		inputs = append(inputs, in)
		return h.Append(in)
	}}
	ctx := execution.WithDeliveryContext(t.Context(), json.RawMessage(`{"reply_to":"質問した相手"}`))
	args := map[string]any{"image_id": images[0].MediaID}
	for _, bad := range []map[string]any{
		{"image_id": "not-a-uuid"}, {"image_id": uuid.NewString()}, {"image_id": images[1].MediaID}, {"image_id": images[2].MediaID},
		{"image_id": images[0].MediaID, "extra": true},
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
	failing := historyimage.Tool{History: h, Deliver: func(context.Context, types.ConversationInput) error { return errors.New("送信失敗") }}
	if _, err := failing.Run(ctx, args); err == nil {
		t.Fatal("配送に失敗したのに成功しました")
	}
	if _, _, err := h.Image(images[0].MediaID); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("再添付前に退避済みIDを画面から取得できました", err)
	}
	if output, err := tool.Run(ctx, args); err != nil || len(output) != 1 || output["accepted"] != true || len(inputs) != 1 {
		t.Fatal(output, err)
	}
	in := inputs[0]
	if in.Record != images[0] || !in.UserAlreadyKnows || in.TextRecord().Text != "" || !in.ModelShouldRespond || in.Role != types.RoleBackground || replyTo != "質問した相手" {
		t.Fatal(in)
	}
	if data, media, err := h.Image(images[0].MediaID); err != nil || media != "image/png" || !bytes.Equal(data, []byte("archived")) {
		t.Fatal("再添付後に元IDで画像を取得できません", err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "conversation-images"))
	if err != nil || len(files) != 2 {
		t.Fatal("再添付のために画像ファイルを複製しています", err)
	}
}
