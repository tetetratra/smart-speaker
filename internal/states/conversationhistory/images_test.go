package conversationhistory

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/conversation"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func imageURL(t *testing.T) string {
	t.Helper()
	pic := image.NewRGBA(image.Rect(0, 0, 2, 2))
	pic.Set(0, 0, color.RGBA{R: 255, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, pic); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestImageHistorySurvivesRestartAndArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	url := imageURL(t)
	images, err := store.SaveImages([]string{url, url})
	if err != nil {
		t.Fatal(err)
	}
	record := types.ConversationRecord{ID: "photo", Role: types.RoleUser, Text: "この写真は？", Images: images}
	if err := store.Append(record); err != nil {
		t.Fatal(err)
	}
	images[0].ID = "変更"
	snapshot := store.Snapshot()
	snapshot[0].Images[0].ID = "変更"
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("base64")) {
		t.Fatal(err, string(raw))
	}
	restored, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	records, urls, err := restored.SnapshotWithImages()
	if err != nil || len(records) != 1 || len(urls) != 2 {
		t.Fatal(err, records, len(urls))
	}
	for _, image := range records[0].Images {
		if urls[image.ID] != url {
			t.Fatal("画像が再起動後に一致しません")
		}
		if data, mime, err := restored.Image(image.ID); err != nil || len(data) != image.Size || mime != "image/png" {
			t.Fatal(err, mime)
		}
	}
	withoutImages := records[0]
	withoutImages.Images = nil
	if conversation.HistoryBytes(records) <= conversation.HistoryBytes([]types.ConversationRecord{withoutImages}) {
		t.Fatal("画像がメモリ化の開始条件に数えられていません")
	}
	if err := restored.ArchivePrefix(records); err != nil {
		t.Fatal(err)
	}
	restored, err = NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	originals := allOriginals(t, restored)
	if len(originals) != 1 || !reflect.DeepEqual(originals[0].Images, records[0].Images) {
		t.Fatal("退避した記録と添付画像の対応が違います", originals)
	}
	urls, err = restored.ImageURLs(originals)
	if err != nil {
		t.Fatal(err)
	}
	for _, image := range originals[0].Images {
		if urls[image.ID] != url {
			t.Fatal("退避後に画像が一致しません")
		}
		if _, _, err := restored.Image(image.ID); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("画面向けに退避済みの画像を返しています", err)
		}
	}
	records, urls, err = restored.SnapshotWithImages()
	if err != nil || len(records) != 0 || len(urls) != 0 {
		t.Fatal(err, records, urls)
	}
}

func TestImageValidationDoesNotLeavePartialUploads(t *testing.T) {
	store, _ := NewStore(filepath.Join(t.TempDir(), "history.json"))
	for _, urls := range [][]string{
		{imageURL(t), "data:image/png;base64,invalid"},
		{"https://example.com/image.png"},
		{"data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte{137, 80, 78, 71, 13, 10, 26, 10})},
		{"data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("not an image"))},
		{"data:image/jpeg;base64," + strings.SplitN(imageURL(t), ",", 2)[1]},
	} {
		if _, err := store.SaveImages(urls); !errors.Is(err, ErrInvalidImage) {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(filepath.Dir(store.path), "conversation-images"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("不正な入力で画像が保存されました")
	}
}

func TestFailedArchivePreservesImage(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewStore(filepath.Join(dir, "history.json"))
	images, err := store.SaveImages([]string{imageURL(t)})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Append(types.ConversationRecord{ID: "photo", Text: "写真", Images: images}); err != nil {
		t.Fatal(err)
	}
	// 一時ファイルと同名のディレクトリを作り、記録の入れ替え前に失敗させる。
	if err := os.Mkdir(store.path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.ArchivePrefix(store.Snapshot()); err == nil {
		t.Fatal("退避が成功しました")
	}
	if _, _, err := store.SnapshotWithImages(); err != nil || len(store.Snapshot()) != 1 {
		t.Fatal("退避失敗で元の記録が変わりました", err)
	}
	store, err = NewStore(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.SnapshotWithImages(); err != nil || len(store.Snapshot()) != 1 {
		t.Fatal("保存失敗で画像か履歴を失いました", err)
	}
}
