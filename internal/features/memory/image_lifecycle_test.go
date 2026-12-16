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

func (c imageOperationReporter) CreateOperations(ctx context.Context, records []types.ConversationRecord, existing []ExistingMemory) ([]Operation, error) {
	ops, err := c.client.CreateOperations(ctx, records, existing)
	c.done <- err
	return ops, err
}

func TestImageOnlyMemoryArchivesOriginalOnlyAfterExtraction(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "成功", true: "API失敗"}[fail], func(t *testing.T) {
			dir := t.TempDir()
			history, _ := conversationhistory.NewStore(filepath.Join(dir, "history.json"))
			var data bytes.Buffer
			if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
				t.Fatal(err)
			}
			url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data.Bytes())
			images, err := history.SaveImages([]string{url})
			if err != nil {
				t.Fatal(err)
			}
			if err := history.Append(types.ConversationRecord{ID: "photo", Role: types.RoleUser, Images: images, CreatedAt: testNow.Add(-time.Hour)}); err != nil {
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
				w.Write([]byte(`{"output_text":"{\"operations\":[{\"action\":\"add\",\"target_id\":\"\",\"content\":\"2026-11-15 11:00に鉢植えの画像を共有した\"}]}"}`))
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
			IdleAction{Hook: hook, History: history}.Run(context.Background())
			var parts []map[string]any
			select {
			case parts = <-payloads:
			case <-time.After(time.Second):
				t.Fatal("画像がメモリ化へ届きません")
			}
			if len(parts) != 3 || !strings.Contains(parts[0]["text"].(string), `"text":"","created_at":"2026-11-15T11:00:00+09:00","images":["`+images[0].ID+`"]`) || !strings.Contains(parts[1]["text"].(string), images[0].ID) || parts[2]["image_url"] != url {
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
			var originals []types.ConversationRecord
			if err := history.WalkOriginals(func(r types.ConversationRecord) bool {
				originals = append(originals, r)
				return true
			}); err != nil {
				t.Fatal(err)
			}
			if len(originals) != 1 || originals[0].Text != "" || len(originals[0].Images) != 1 || originals[0].Images[0] != images[0] {
				t.Fatal("再起動後の会話と画像の対応が違います", originals)
			}
			if urls, err := history.ImageURLs(originals); err != nil || urls[images[0].ID] != url {
				t.Fatal("再起動後に元の画像が読めません", err)
			}
			if fail {
				if _, _, err := history.Image(images[0].ID); err != nil || len(history.Snapshot()) != 1 {
					t.Fatal("API失敗で元画像を失いました", err)
				}
			} else {
				if _, _, err := history.Image(images[0].ID); err == nil || len(history.Snapshot()) != 0 {
					t.Fatal("画像が通常の会話から除かれていません", err)
				}
				reloaded, err := NewStore(filepath.Join(dir, "memories.json"))
				if err != nil {
					t.Fatal(err)
				}
				got := reloaded.Snapshot()
				if len(got) != 1 || got[0].Content != "2026-11-15 11:00に鉢植えの画像を共有した" {
					t.Fatal("メモリには画像の日時と概要だけを残す想定です", got)
				}
			}
		})
	}
}
