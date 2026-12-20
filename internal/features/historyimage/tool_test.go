package historyimage_test

import (
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/features/historyimage"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestReadRequiresAttachmentAndBrainDelivery(t *testing.T) {
	h, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	images, err := h.SaveImages([]types.PreparedConversationImage{
		{Data: []byte("archived"), MediaType: "image/png"},
		{Data: []byte("orphan"), MediaType: "image/png"},
	})
	if err != nil {
		t.Fatal(err)
	}
	record := types.ConversationRecord{ID: "record", Images: images[:1]}
	if err := h.Append(record); err != nil {
		t.Fatal(err)
	}
	if err := h.ArchivePrefix(h.Snapshot()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Image(images[0].ID); err == nil {
		t.Fatal("従来の画面用の読み出しには退避済みの画像を出さない")
	}
	tool := historyimage.Tool{Read: h.RecordedImage}
	args := map[string]any{"image_id": images[0].ID}
	if _, err := tool.Run(t.Context(), args); err == nil {
		t.Fatal("頭脳AIのターン外へ画像を読み出せてしまいます")
	}
	var delivered string
	ctx := historyimage.WithDelivery(t.Context(), func(url string) { delivered = url })
	for _, bad := range []map[string]any{
		{"image_id": "../outside"}, {"image_id": "https://example.com/image"}, {"image_id": uuid.NewString()},
		{"image_id": images[1].ID}, {"image_id": images[0].ID, "path": "/tmp/other"},
	} {
		if _, err := tool.Run(ctx, bad); err == nil || delivered != "" {
			t.Fatalf("履歴に属する画像ID以外を読んではいけません: %v", bad)
		}
	}
	if out, err := tool.Run(ctx, args); err != nil || delivered != "data:image/png;base64,YXJjaGl2ZWQ=" ||
		out["image_id"] != images[0].ID || out["loaded"] != true || len(out) != 2 {
		t.Fatalf("退避済みであっても既知のIDの添付は画像を別経路で読み出せます: %v (%v)", out, err)
	}
}
