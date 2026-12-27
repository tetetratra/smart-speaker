package conversationhistory

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/conversation/attachments"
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
	prepared, err := attachments.Prepare([]string{url, url}, 0)
	if err != nil {
		t.Fatal(err)
	}
	images, err := store.SaveImages(prepared)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Unix(10, 0)
	if err := store.Append(types.ConversationInput{ID: "previous", Role: types.RoleUserPost, CreatedAt: start, Record: types.ConversationRecord{Text: "前の会話"}}); err != nil {
		t.Fatal(err)
	}
	for i, image := range images {
		id := []string{"photo-1", "photo-2"}[i]
		if err := store.Append(types.ConversationInput{ID: id, Role: types.RoleUserPost, CreatedAt: start.Add(time.Hour), ConversationFlags: types.ConversationFlags{UserAlreadyKnows: true}, Record: image}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Append(types.ConversationInput{ID: "question", Role: types.RoleUserPost, CreatedAt: start.Add(time.Hour), ConversationFlags: types.ConversationFlags{ModelShouldRespond: true}, Record: types.ConversationRecord{Text: "この写真は？"}}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte("base64")) || bytes.Contains(raw, []byte(`"Images"`)) {
		t.Fatal(err, string(raw))
	}
	restored, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	records, urls, err := restored.SnapshotWithImages()
	if err != nil || len(records) != 4 || len(urls) != 2 {
		t.Fatal(err, records, len(urls))
	}
	if _, past, id := restored.ConversationSnapshot(); past != 1 || id != "photo-1" {
		t.Fatal("画像は続く本文と同じ会話に入る", past, id)
	}
	for i, image := range images {
		got, ok := records[i+1].Record.(types.ConversationMediaRecord)
		if !ok || got != image || urls[image.MediaID] != url || !records[i+1].UserAlreadyKnows || records[i+1].ModelShouldRespond {
			t.Fatal("画像が再起動後に一致しません", got, records[i+1])
		}
		if data, mime, err := restored.Image(image.MediaID); err != nil || len(data) != image.SizeBytes || mime != "image/png" {
			t.Fatal(err, mime)
		}
	}
	if !records[3].ModelShouldRespond || records[3].TextRecord().Text != "この写真は？" {
		t.Fatal("本文と応答フラグが再起動後に一致しません", records[3])
	}
	if err := restored.ArchivePrefix(records); err != nil {
		t.Fatal(err)
	}
	restored, err = NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	originals := allOriginals(t, restored)
	if len(originals) != len(records) {
		t.Fatal("退避した記録数が違います", originals)
	}
	urls, err = restored.ImageURLs(originals)
	if err != nil {
		t.Fatal(err)
	}
	for _, image := range images {
		if urls[image.MediaID] != url {
			t.Fatal("退避後に画像が一致しません")
		}
		if _, _, err := restored.Image(image.MediaID); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("画面向けに退避済みの画像を返しています", err)
		}
		if got, err := restored.RecordedImageRef(image.MediaID); err != nil || got != image {
			t.Fatal("ツールが退避済みの画像を参照できません", got, err)
		}
	}

	records, urls, err = restored.SnapshotWithImages()
	if err != nil || len(records) != 0 || len(urls) != 0 {
		t.Fatal(err, records, urls)
	}
}

func TestFailedArchivePreservesImage(t *testing.T) {
	dir := t.TempDir()
	store, _ := NewStore(filepath.Join(dir, "history.json"))
	prepared, err := attachments.Prepare([]string{imageURL(t)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	images, err := store.SaveImages(prepared)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Append(types.ConversationInput{ID: "photo", Record: images[0]}); err != nil {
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

func TestLegacyImagesBecomeSeparateRecordsWithoutCopyingFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	images, err := store.SaveImages([]types.PreparedConversationImage{{Data: []byte("example"), MediaType: "image/png"}})
	if err != nil {
		t.Fatal(err)
	}
	image := images[0]
	entry := `{"id":"` + image.MediaID + `","media_type":"image/png","size":7}`
	raw := `{"version":2,"records":[` +
		`{"ID":"archived","Role":"user_post","Images":[` + entry + `],"archived":true},` +
		`{"ID":"current","Role":"user_post","Source":"text_input","Title":"質問","Text":"どんな写真？","Images":[` + entry + `],"model_should_respond":true},` +
		`{"ID":"image-only","Role":"user_post","Images":[` + entry + `]}],"current_conversation_start_id":"current"}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err = NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, past, boundary := store.ConversationSnapshot()
	if len(rows) != 3 || past != 0 || boundary != "current/media/1" ||
		rows[0].ID != boundary || rows[0].Record != image || rows[0].ModelShouldRespond ||
		rows[1].ID != "current" || rows[1].TextRecord().Text != "どんな写真？" || !rows[1].ModelShouldRespond ||
		rows[2].ID != "image-only" || rows[2].Record != image {
		t.Fatal(rows, past, boundary)
	}
	if got := allOriginals(t, store); len(got) != 4 || got[3].ID != "archived" || got[3].Record != image {
		t.Fatal("退避済み記録が維持されていません", got)
	}
	// 開くだけでは旧ファイルを書き換えない。通常の追記で新形式に移る。
	if before, err := os.ReadFile(path); err != nil || string(before) != raw {
		t.Fatal("読み込みがソースを変更しました", err)
	}
	if err := store.Append(types.ConversationInput{ID: "next", Record: types.ConversationRecord{Text: "次"}}); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reopenedRows, _, reopenedBoundary := reopened.ConversationSnapshot()
	if len(reopenedRows) != 4 || reopenedBoundary != boundary ||
		!slices.EqualFunc(rows, reopenedRows[:3], func(a, b types.ConversationInput) bool { return a.ID == b.ID }) {
		t.Fatal(reopenedRows, reopenedBoundary)
	}
	files, err := os.ReadDir(filepath.Join(dir, "conversation-images"))
	if err != nil || len(files) != 1 || files[0].Name() != image.MediaID {
		t.Fatal("画像ファイルが改名または複製されました", files, err)
	}
}

// 画像も本文と同じ過去・時間・フラグの条件で詳細を省き、既知の画像は現在の会話でも再送しない。
func TestModelImageDetailFlags(t *testing.T) {
	for _, age := range []time.Duration{6*time.Hour - time.Second, 6 * time.Hour, 7 * time.Hour} {
		for _, past := range []bool{false, true} {
			for _, retain := range []bool{false, true} {
				for _, known := range []bool{false, true} {
					t.Run(fmt.Sprintf("age=%v/past=%t/retain=%t/known=%t", age, past, retain, known), func(t *testing.T) {
						store, path := newTestStore(t)
						prepared, err := attachments.Prepare([]string{imageURL(t)}, 0)
						if err != nil {
							t.Fatal(err)
						}
						images, err := store.SaveImages(prepared)
						if err != nil {
							t.Fatal(err)
						}
						// 6時間の境界は実時計のわずかなずれを避けるため過去1秒前とちょうどのケースで検証する。
						now := time.Now()
						original := types.ConversationInput{ID: "photo", Role: types.RoleUserPost, CreatedAt: now.Add(-age), Title: "画像", Record: images[0], ConversationFlags: types.ConversationFlags{RetainTitleOnly: retain, ModelAlreadyKnows: known}}
						if err := store.Append(original); err != nil {
							t.Fatal(err)
						}
						if past {
							if err := store.Append(types.ConversationInput{ID: "next", Role: types.RoleUserPost, CreatedAt: now, Record: types.ConversationRecord{Text: "質問"}}); err != nil {
								t.Fatal(err)
							}
						}
						for _, reopened := range []bool{false, true} {
							if reopened {
								store, err = NewStore(path)
								if err != nil {
									t.Fatal(err)
								}
							}
							rows, count, _ := store.ModelConversationSnapshot()
							wantRef := known || past && retain && age >= 6*time.Hour
							if (count > 0) != past {
								t.Fatal("境界", count)
							}
							if wantRef {
								if rows[0].TextRecord().Text != images[0].ReferenceText() {
									t.Fatal("参照がありません", rows[0])
								}
							} else if rows[0].Record != images[0] {
								t.Fatal("画像を省略してはいけません", rows[0])
							}
							urls, err := store.ImageURLs(rows)
							if err != nil || len(urls) != map[bool]int{false: 1, true: 0}[wantRef] {
								t.Fatal("画像の送信可否", err, len(urls))
							}
							got := store.Snapshot()[0]
							if got.Record != images[0] || got.RetainTitleOnly != retain || got.ModelAlreadyKnows != known {
								t.Fatal("原本を変更しました", got)
							}
							if _, _, err := store.Image(images[0].MediaID); err != nil {
								t.Fatal(err)
							}
						}
					})
				}
			}
		}
	}
}
