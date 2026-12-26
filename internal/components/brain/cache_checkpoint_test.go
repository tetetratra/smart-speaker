package brain

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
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
			initial := []types.ConversationInput{
				{ID: "one", Role: types.RoleUser, CreatedAt: time.Unix(10, 0), Record: types.ConversationRecord{Text: "最初の記録"}},
				{ID: "photo", Role: types.RoleUserPost, CreatedAt: time.Unix(11, 0), Record: images[0]},
				{ID: "two", Role: types.RoleUserPost, CreatedAt: time.Unix(11, 0), Record: types.ConversationRecord{Text: "画像つきの記録"}},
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
				if err = json.Unmarshal(file, &fields); err != nil || len(fields) != 2 || string(fields["record_count"]) != "3" || fields["prefix_digest"] == nil ||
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
				{
					body := initial[0].TextRecord()
					body.Text = "同じIDの別の本文"
					initial[0].Record = body
				}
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
				rows := make([]map[string]any, 0, len(initial))
				for _, input := range initial {
					rows = append(rows, map[string]any{"input": input})
				}
				raw, err := json.Marshal(map[string]any{"version": 3, "records": rows, "current_conversation_start_id": initial[0].ID})
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(historyPath, raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg.History = openHistory()
			if name != "identical" {
				if err := cfg.History.Append(types.ConversationInput{ID: "three", Role: types.RoleUser, CreatedAt: time.Unix(12, 0), Record: types.ConversationRecord{Text: "今回の記録"}}); err != nil {
					t.Fatal(err)
				}
			}
			runBrainRequest(t, cfg)
			if got := lookupBoundaries(api.payloads[0]); !reflect.DeepEqual(got, []int{0, 6}) {
				t.Fatalf("初回の境目: %v", got)
			}
			want := []int{0, 7}
			if name == "unchanged" {
				want = []int{0, 6, 7}
			}
			if name == "identical" {
				want = []int{0, 6}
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
		input, correct := e.(types.EventBrainDecision)
		if !ok || !correct || input.Record.TextRecord().Text != "確認したよ" {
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
	s.commit(checkpointCandidate{order: recent, value: checkpointFile{historyCheckpoint: historyCheckpoint{Count: 2, Digest: strings.Repeat("b", 64)}}})
	s.commit(checkpointCandidate{order: old, value: checkpointFile{historyCheckpoint: historyCheckpoint{Count: 1, Digest: strings.Repeat("a", 64)}}})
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
	value := checkpointFile{historyCheckpoint: historyCheckpoint{Count: 1, Digest: strings.Repeat("a", 64)}}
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

func TestFinalizedPrefixStaysStableAcrossRolloversAndRestart(t *testing.T) {
	cfg := testStage(t, &fakeAPI{}, &lightTool{}).cfg
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	cfg.HistoryCheckpointPath = filepath.Join(dir, "prefix.json")
	var err error
	cfg.History, err = conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Unix(2, 0)
	for _, r := range []types.ConversationInput{
		{ID: "one", Role: types.RoleUser, CreatedAt: start, Record: types.ConversationRecord{Text: "残す内容"}},
		{ID: "temp", Role: types.RoleTool, Source: "list_actions", Title: "list_actions", CreatedAt: start.Add(time.Second), Record: types.ConversationRecord{Text: "取り除く応答"}},
	} {
		if _, err := cfg.History.AppendToConversation(r.WithFlags(types.ConversationFlags{RetainTitleOnly: r.Role == types.RoleTool})); err != nil {
			t.Fatal(err)
		}
	}
	makeStage := func() *stage {
		t.Helper()
		s := &stage{cfg: cfg}
		s.checkpoint.load(cfg.HistoryCheckpointPath)
		return s
	}
	s := makeStage()
	settings := s.requestSettings(nil, s.modelFor(""))
	if _, checkpoint, err := s.prompt(types.BrainRequest{}, settings); err != nil {
		t.Fatal(err)
	} else {
		s.checkpoint.commit(checkpoint)
	}
	second := start.Add(conversationhistory.ChunkGap)
	if err := cfg.History.Append(types.ConversationInput{ID: "two", Role: types.RoleUser, CreatedAt: second, Record: types.ConversationRecord{Text: "現在の話題"}}); err != nil {
		t.Fatal(err)
	}
	if err := cfg.History.Append(types.ConversationInput{ID: "late", Role: types.RoleBackground, CreatedAt: second.Add(time.Second), Record: types.ConversationRecord{Text: "遅れて来た全文"}}); err != nil {
		t.Fatal(err)
	}
	toParts := func(raw json.RawMessage) []map[string]any {
		t.Helper()
		var x struct{ Content []map[string]any }
		if err := json.Unmarshal(raw, &x); err != nil {
			t.Fatal(err)
		}
		return x.Content
	}
	raw, checkpoint, err := s.prompt(types.BrainRequest{}, settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "取り除く応答") || !strings.Contains(string(raw), "遅れて来た全文") {
		t.Fatal(string(raw))
	}
	s.checkpoint.commit(checkpoint)
	first := toParts(raw)
	if first[3]["prompt_cache_breakpoint"] == nil {
		t.Fatal(first)
	}
	cfg.History, err = conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.History.Append(types.ConversationInput{ID: "three", Role: types.RoleUser, CreatedAt: second.Add(2 * time.Second), Record: types.ConversationRecord{Text: "現在の続き"}}); err != nil {
		t.Fatal(err)
	}
	fresh := makeStage()
	restarted, thirdCheckpoint, err := fresh.prompt(types.BrainRequest{Input: &types.ConversationInput{Record: types.ConversationRecord{Text: "遅れて来た全文"}}}, settings)
	if err != nil {
		t.Fatal(err)
	}
	resumed := toParts(restarted)
	if !reflect.DeepEqual(first[:4], resumed[:4]) || resumed[5]["prompt_cache_breakpoint"] == nil || !strings.Contains(resumed[len(resumed)-1]["text"].(string), "遅れて来た全文") {
		t.Fatal(resumed)
	}
	fresh.checkpoint.commit(thirdCheckpoint)
	if _, err := cfg.History.AppendToConversation(types.ConversationInput{ID: "temp2", Role: types.RoleTool, Source: "list_memories", Title: "list_memories", CreatedAt: second.Add(3 * time.Second), Record: types.ConversationRecord{Text: "二度目に取り除く結果"}, ConversationFlags: types.ConversationFlags{RetainTitleOnly: true}}); err != nil {
		t.Fatal(err)
	}
	_, beforeThird, err := fresh.prompt(types.BrainRequest{}, settings)
	if err != nil {
		t.Fatal(err)
	}
	fresh.checkpoint.commit(beforeThird)
	if err := cfg.History.Append(types.ConversationInput{ID: "four", Role: types.RoleUser, CreatedAt: second.Add(conversationhistory.ChunkGap + 2*time.Second), Record: types.ConversationRecord{Text: "次の話題"}}); err != nil {
		t.Fatal(err)
	}
	third, _, err := makeStage().prompt(types.BrainRequest{}, settings)
	if err != nil {
		t.Fatal(err)
	}
	rollover := toParts(third)
	if !reflect.DeepEqual(first[:4], rollover[:4]) || rollover[7]["prompt_cache_breakpoint"] == nil || strings.Contains(string(third), "二度目に取り除く結果") {
		t.Fatal(rollover)
	}

}

func TestSixHourOmissionInvalidatesOnlyChangedCachePrefix(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "history.json")
		history, err := conversationhistory.NewStore(path)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		appendRow := func(id, role, text string, at time.Time, compact bool) {
			t.Helper()
			if err := history.Append(types.ConversationInput{ID: id, Role: role, CreatedAt: at, Title: id, Record: types.ConversationRecord{Text: text}, ConversationFlags: types.ConversationFlags{RetainTitleOnly: compact}}); err != nil {
				t.Fatal(err)
			}
		}
		appendRow("past", types.RoleTool, "過去の詳細", now.Add(-2*time.Hour), true)
		appendRow("current", types.RoleUserPost, "現在の詳細", now.Add(-time.Hour), true)
		cfg := Config{History: history, Model: "fixture", Instructions: "固定の指示", HistoryCheckpointPath: filepath.Join(t.TempDir(), "prefix.json")}
		fresh := func() *stage { s := &stage{cfg: cfg}; s.checkpoint.load(cfg.HistoryCheckpointPath); return s }
		s := fresh()
		settings := s.requestSettings(nil, s.modelFor(""))
		prompt := func(s *stage) ([]map[string]any, checkpointCandidate) {
			t.Helper()
			raw, candidate, err := s.prompt(types.BrainRequest{}, settings)
			if err != nil {
				t.Fatal(err)
			}
			var input struct{ Content []map[string]any }
			if err := json.Unmarshal(raw, &input); err != nil {
				t.Fatal(err)
			}
			s.checkpoint.commit(candidate)
			return input.Content, candidate
		}
		first, c1 := prompt(s)
		same, c2 := prompt(s)
		if c1.value != c2.value || !reflect.DeepEqual(first[:3], same[:3]) {
			t.Fatal("6時間未満の同一履歴が変わった")
		}
		appendRow("continuation", types.RoleAgent, "続き", now, false)
		stable, c3 := prompt(s)
		if stable[2]["prompt_cache_breakpoint"] == nil || c3.value.Finalized != c1.value.Finalized {
			t.Fatal("変更のない過去・履歴末尾を再利用できない", stable)
		}
		time.Sleep(4 * time.Hour)
		appendRow("after", types.RoleAgent, "さらに続き", time.Now(), false)
		expired, c4 := prompt(s)
		if strings.Contains(expired[1]["text"].(string), "過去の詳細") || !strings.Contains(expired[2]["text"].(string), "現在の詳細") {
			t.Fatal("過去の本文だけを6時間で省略していない", expired)
		}
		if c4.value.Finalized == c3.value.Finalized || expired[3]["prompt_cache_breakpoint"] != nil {
			t.Fatal("本文が変わった以前のキャッシュ境界を再利用した", expired)
		}
		history, err = conversationhistory.NewStore(path)
		if err != nil {
			t.Fatal(err)
		}
		cfg.History = history
		appendRow("restart", types.RoleAgent, "再起動後", time.Now(), false)
		recovered, _ := prompt(fresh())
		if recovered[4]["prompt_cache_breakpoint"] == nil {
			t.Fatal("省略後の一致した入力を再起動後に再利用できない", recovered)
		}
		t.Log("6時間未満は入力接頭辞が一致。6時間経過で本文のある接頭辞の照合が不一致になり、古い境界を再利用しない。省略後は再起動後も再利用できる。実サービスのヒット数は未計測。")
	})
}
