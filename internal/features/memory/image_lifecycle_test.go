package memory

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type imageOperationReporter struct {
	client *OpenAIClient
	done   chan error
}

func (c imageOperationReporter) CreateOperations(ctx context.Context, records []types.ConversationInput, existing []ExistingMemory) ([]Operation, error) {
	ops, err := c.client.CreateOperations(ctx, records, existing)
	c.done <- err
	return ops, err
}

func TestImageMemoryArchivesOriginalOnlyAfterExtraction(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "成功", true: "API失敗"}[fail], func(t *testing.T) {
			dir := t.TempDir()
			history, _ := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
			var data bytes.Buffer
			if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
				t.Fatal(err)
			}
			url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
			images, err := history.SaveImages([]types.PreparedConversationImage{{Data: data.Bytes(), MediaType: "image/png"}})
			if err != nil {
				t.Fatal(err)
			}
			if err := history.Append(types.ConversationInput{ID: "photo", Role: types.RoleUserPost, CreatedAt: testNow.Add(-time.Hour), Record: images[0]}); err != nil {
				t.Fatal(err)
			}
			if err := history.Append(types.ConversationInput{ID: "photo-text", Role: types.RoleUserPost, CreatedAt: testNow.Add(-time.Hour), Record: types.ConversationRecord{Text: "育てている植物です"}}); err != nil {
				t.Fatal(err)
			}
			if err := history.Append(types.ConversationInput{ID: "next", Role: types.RoleUserPost, CreatedAt: testNow, Record: types.ConversationRecord{Text: "次の会話"}}); err != nil {
				t.Fatal(err)
			}
			payloads := make(chan []map[string]any, 1)
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload struct {
					Input []struct{ Content json.RawMessage }
				}
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				var parts []map[string]any
				if err := json.Unmarshal(payload.Input[1].Content, &parts); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				payloads <- parts
				if fail {
					http.Error(w, "画像解析に失敗", 500)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(`{"output_text":"{\"operations\":[{\"action\":\"add\",\"target_id\":\"\",\"content\":\"ユーザーは植物を育てている\"}]}"}`))
			}))
			defer api.Close()
			client, err := NewOpenAIClient(OpenAIClientConfig{APIKey: "local", Model: "local", Endpoint: api.URL, ImageURLs: history.ImageURLs})
			if err != nil {
				t.Fatal(err)
			}
			memories, err := NewStore(filepath.Join(dir, "memories.json"))
			if err != nil {
				t.Fatal(err)
			}
			finished := make(chan error, 1)
			notices := make(chan types.ConversationInput, 1)
			hook, err := NewCreatorHook(CreatorHookConfig{OperationCreator: imageOperationReporter{client, finished}, Memory: memories, MaxHistoryBytes: 1, Now: func() time.Time { return testNow }, Deliver: func(_ context.Context, input types.ConversationInput) error { notices <- input; return nil }})
			if err != nil {
				t.Fatal(err)
			}
			hook.MemorizeOld(context.Background(), history)
			var parts []map[string]any
			select {
			case parts = <-payloads:
			case <-time.After(time.Second):
				t.Fatal("画像がメモリ化へ届きません")
			}
			if len(parts) != 3 || !strings.Contains(parts[0]["text"].(string), images[0].MediaID) || !strings.Contains(parts[1]["text"].(string), images[0].MediaID) || parts[2]["image_url"] != url {
				t.Fatal("画像と発言の対応が違います")
			}
			select {
			case err := <-finished:
				if (err != nil) != fail {
					t.Fatal(err)
				}
			case <-time.After(time.Second):
				t.Fatal("メモリ化が終了しません")
			}
			select {
			case <-notices:
			case <-time.After(time.Second):
				t.Fatal("メモリ化の結果が届きません")
			}
			history, err = conversationhistory.NewStore(filepath.Join(dir, "history.json"))
			if err != nil {
				t.Fatal(err)
			}
			var originals []types.ConversationInput
			if err := history.WalkOriginals(func(r types.ConversationInput) bool {
				originals = append(originals, r)
				return true
			}); err != nil {
				t.Fatal(err)
			}
			if len(originals) != 3 || originals[1].TextRecord().Text != "育てている植物です" || originals[2].Record != images[0] {
				t.Fatal("再起動後の会話と画像の対応が違います", originals)
			}
			if urls, err := history.ImageURLs(originals); err != nil || urls[images[0].MediaID] != url {
				t.Fatal("再起動後に元の画像が読めません", err)
			}
			if fail {
				if _, _, err := history.Image(images[0].MediaID); err != nil || len(history.Snapshot()) != 3 {
					t.Fatal("API失敗で元画像を失いました", err)
				}
			} else {
				if _, _, err := history.Image(images[0].MediaID); err == nil || len(history.Snapshot()) != 1 || len(memories.Snapshot()) != 1 {
					t.Fatal("画像か記憶の寿命が違います", err)
				}
			}
		})
	}
}
