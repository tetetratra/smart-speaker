package brain

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestRestartLooksUpOnlyAnUnchangedHistoryPrefix(t *testing.T) {
	const answer = `{"id":"fixture","output":[{"type":"message","content":[{"type":"output_text","text":"{\"text\":\"確認したよ\"}"}]}]}`
	for _, name := range []string{"unchanged", "identical", "role rename", "id rename", "reordered", "edited", "memory", "image", "tools", "instructions", "corrupt", "unwritable"} {
		t.Run(name, func(t *testing.T) {
			api := &fakeAPI{replies: []string{answer, answer}}
			cfg := testStage(t, api, &lightTool{}).cfg
			dir := t.TempDir()
			historyPath := filepath.Join(dir, "conversation-history.json")
			cfg.HistoryCheckpointPath = filepath.Join(dir, "brain-history-prefix.json")
			if name == "unwritable" {
				cfg.HistoryCheckpointPath = dir
			}
			openHistory := func() *conversationhistory.Store {
				t.Helper()
				h, err := conversationhistory.NewStore(historyPath)
				if err != nil {
					t.Fatal(err)
				}
				return h
			}
			cfg.History = openHistory()
			images, err := cfg.History.SaveImages([]types.PreparedConversationImage{{MediaType: "image/png", Data: []byte("fixture original image")}})
			if err != nil {
				t.Fatal(err)
			}
			initial := []types.ConversationRecord{
				{ID: "one", Role: types.RoleUser, Text: "最初の記録", CreatedAt: time.Unix(10, 0)},
				{ID: "two", Role: types.RoleUserPost, Text: "画像つきの記録", Images: images, CreatedAt: time.Unix(11, 0)},
			}
			for _, record := range initial {
				if err := cfg.History.Append(record); err != nil {
					t.Fatal(err)
				}
			}
			runBrainRequest(t, cfg)

			if name != "unwritable" {
				file, err := os.ReadFile(cfg.HistoryCheckpointPath)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]json.RawMessage
				if err = json.Unmarshal(file, &fields); err != nil || len(fields) != 2 || string(fields["record_count"]) != "2" || fields["prefix_digest"] == nil ||
					strings.Contains(string(file), "最初の記録") || strings.Contains(string(file), "fixture original image") {
					t.Fatalf("保存するのは件数と照合値のみです: %s (%v)", file, err)
				}
			}

			// 元のStoreを使わず、2回目は同じデータディレクトリのファイルを読み直す。
			switch name {
			case "role rename":
				initial[0].Role = types.RoleAgent
			case "id rename":
				initial[0].ID = "renamed"
			case "reordered":
				initial[0], initial[1] = initial[1], initial[0]
			case "edited":
				initial[0].Text = "同じIDの別の本文"
			case "memory":
				if _, _, err := cfg.Memory.Upsert(memory.UpsertInput{Content: "違うメモリ"}); err != nil {
					t.Fatal(err)
				}
			case "image":
				imageFiles, err := filepath.Glob(filepath.Join(dir, "conversation-images", "*"))
				if err != nil || len(imageFiles) != 1 {
					t.Fatalf("画像ファイルが見つかりません: %v %v", imageFiles, err)
				}
				if err := os.WriteFile(imageFiles[0], []byte("same ID different image"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "tools":
				cfg.Tools = func() []any { return []any{map[string]any{"type": "function", "name": "changed"}} }
			case "instructions":
				cfg.Instructions = "前回と違う指示"
			case "corrupt":
				if err := os.WriteFile(cfg.HistoryCheckpointPath, []byte(`{"record_count":2`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			// 合成ファイルに限り、同じIDの編集や並べ替えを模擬する。
			if name == "role rename" || name == "id rename" || name == "reordered" || name == "edited" {
				raw, err := json.Marshal(map[string]any{"version": 1, "records": initial})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(historyPath, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg.History = openHistory()
			if name != "identical" {
				if err := cfg.History.Append(types.ConversationRecord{ID: "three", Role: types.RoleUser, Text: "今回の記録", CreatedAt: time.Unix(12, 0)}); err != nil {
					t.Fatal(err)
				}
			}
			runBrainRequest(t, cfg)
			if got := lookupBoundaries(api.payloads[0]); !reflect.DeepEqual(got, []int{0, 5}) {
				t.Fatalf("初回の境目: %v", got)
			}
			want := []int{0, 6}
			if name == "unchanged" {
				want = []int{0, 5, 6}
			}
			if name == "identical" {
				want = []int{0, 5}
			}
			if got := lookupBoundaries(api.payloads[1]); !reflect.DeepEqual(got, want) {
				t.Fatalf("再起動後の境目: %v、期待 %v", got, want)
			}
		})
	}
}

func runBrainRequest(t *testing.T, cfg Config) {
	t.Helper()
	node, err := NewStage(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	done := make(chan struct{})
	go func() {
		defer close(done)
		node.Run(ctx)
	}()
	defer func() { cancel(); <-done }()
	select {
	case node.Upstream <- types.EventBrainRequest{BrainRequest: types.BrainRequest{RequestID: "test-restart"}}:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case e, ok := <-node.Downstream:
		input, correct := e.(types.EventConversationInput)
		if !ok || !correct || input.Record.Text != "確認したよ" {
			t.Fatalf("応答: %v", e)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func lookupBoundaries(payload map[string]any) []int {
	input := payload["input"].([]any)[0].(map[string]any)
	var boundaries []int
	for i, part := range input["content"].([]any) {
		if part.(map[string]any)["prompt_cache_breakpoint"] != nil {
			boundaries = append(boundaries, i)
		}
	}
	return boundaries
}

func TestOlderCompletionDoesNotReplaceCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "brain-history-prefix.json")
	s := &checkpointStore{}
	s.load(path)
	old, _ := s.snapshot()
	recent, _ := s.snapshot()
	s.commit(checkpointCandidate{order: recent, value: historyCheckpoint{Count: 2, Digest: strings.Repeat("b", 64)}})
	s.commit(checkpointCandidate{order: old, value: historyCheckpoint{Count: 1, Digest: strings.Repeat("a", 64)}})
	reopened := &checkpointStore{}
	reopened.load(path)
	if _, got := reopened.snapshot(); got.Count != 2 || got.Digest != strings.Repeat("b", 64) {
		t.Fatalf("保存済みの境目が巻き戻りました: %v", got)
	}
}

func TestCheckpointRetriesAfterWriteDirectoryRecovers(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(dir, []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "brain-history-prefix.json")
	s := &checkpointStore{}
	s.load(path)
	value := historyCheckpoint{Count: 1, Digest: strings.Repeat("a", 64)}
	first, _ := s.snapshot()
	s.commit(checkpointCandidate{order: first, value: value})
	next, got := s.snapshot()
	if got != value {
		t.Fatalf("一時的な失敗後は起動中だけ境目を使う: %v", got)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	s.commit(checkpointCandidate{order: next, value: value})
	reopened := &checkpointStore{}
	reopened.load(path)
	if _, got := reopened.snapshot(); got != value {
		t.Fatalf("同じ境目でも保存を再試行する: %v", got)
	}
}
