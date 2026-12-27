package brain

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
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
	second := start.Add(7 * time.Hour)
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
	if err := cfg.History.Append(types.ConversationInput{ID: "four", Role: types.RoleUser, CreatedAt: second.Add(7 * time.Hour), Record: types.ConversationRecord{Text: "次の話題"}}); err != nil {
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

// 実際の頭脳AIのHTTPリクエストを捕捉し、時間経過と履歴追加で前回の
// キャッシュ対象の入力が変わらないことを検証する。外部APIの課金・待機は不要。
type cacheTestTransport func(*http.Request) (*http.Response, error)

func (f cacheTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLongConversationKeepsCacheableHistoryUntilNextConversation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const answer = `{"id":"fixture","output":[{"type":"message","content":[{"type":"output_text","text":"{\"text\":\"確認したよ\"}"}]}]}`
		dir := t.TempDir()
		path := filepath.Join(dir, "history.json")
		history, err := conversationhistory.NewStore(path)
		if err != nil {
			t.Fatal(err)
		}
		memories, err := memory.NewStore(filepath.Join(dir, "memories.json"))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := memories.Upsert(memory.UpsertInput{Content: "固定の長期メモリ"}); err != nil {
			t.Fatal(err)
		}

		var requests []map[string]any
		client := &http.Client{Transport: cacheTestTransport(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				return nil, err
			}
			requests = append(requests, payload)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer)), Header: make(http.Header)}, nil
		})}
		cfg := Config{APIKey: "local-test", Endpoint: "https://fixture.invalid/responses", Model: "fixture", Instructions: "固定の指示", Client: client,
			Memory: memories, Generation: generation.NewStore(), Executor: execution.New(nil), History: history, HistoryCheckpointPath: filepath.Join(dir, "prefix.json")}
		fresh := func() *stage {
			s := &stage{cfg: cfg, node: &graph.Stage{Downstream: make(chan types.Event, 20)}}
			s.checkpoint.load(cfg.HistoryCheckpointPath)
			return s
		}
		s := fresh()
		appendRow := func(id, role, text string, at time.Time, compact bool) types.ConversationInput {
			t.Helper()
			input := types.ConversationInput{ID: id, Role: role, CreatedAt: at, Title: id, Record: types.ConversationRecord{Text: text}, ConversationFlags: types.ConversationFlags{RetainTitleOnly: compact}}
			if err := cfg.History.Append(input); err != nil {
				t.Fatal(err)
			}
			return input
		}
		// 過去の会話には、内容の大きいツール結果と時刻のずれた小さい通知が混在する。
		now := time.Now()
		appendRow("old-user", types.RoleUser, "前の質問", now.Add(-6*time.Hour), false)
		appendRow("old-tool", types.RoleTool, strings.Repeat("朝のニュース詳細 ", 4000), now.Add(-5*time.Hour-50*time.Minute), true)
		appendRow("old-event", types.RoleSystem, "音声セッション開始の詳細", now.Add(-5*time.Hour-40*time.Minute), true)
		appendRow("old-event2", types.RoleSystem, "センサー通知の詳細", now.Add(-5*time.Hour-20*time.Minute), true)

		// content のうち最終要素は現在時刻など毎回変わる情報なので、
		// キャッシュ対象の履歴だけを比較する。境界指定そのものは別に検証する。
		parts := func(payload map[string]any) []map[string]any {
			input := payload["input"].([]any)[0].(map[string]any)["content"].([]any)
			out := make([]map[string]any, 0, len(input)-1)
			for _, v := range input[:len(input)-1] {
				part := v.(map[string]any)
				copy := make(map[string]any, len(part))
				for k, v := range part {
					if k != "prompt_cache_breakpoint" {
						copy[k] = v
					}
				}
				out = append(out, copy)
			}
			return out
		}
		ask := func(i int) map[string]any {
			t.Helper()
			input := appendRow(fmt.Sprintf("turn-%d", i), types.RoleUser, fmt.Sprintf("質問%d", i), time.Now(), false)
			before := len(requests)
			s.think(t.Context(), types.BrainRequest{RequestID: input.ID, Input: &input})
			got := records(s)
			if len(requests) != before+1 || len(got) != 1 || got[0].TextRecord().Text != "確認したよ" {
				t.Fatal("頭脳AIの応答に失敗", len(requests), got)
			}
			appendRow(fmt.Sprintf("reply-%d", i), types.RoleAgent, got[0].TextRecord().Text, time.Now(), false)
			return requests[before]
		}
		previous := ask(0)
		if !strings.Contains(promptText(previous), "朝のニュース詳細") {
			t.Fatal("6時間未満の詳細が消えた")
		}
		// 20分おきに3時間の会話を継続。途中の3つの6時間境界をまたぐ。
		for i := 1; i <= 9; i++ {
			time.Sleep(20 * time.Minute)
			if i == 5 {
				cfg.History, err = conversationhistory.NewStore(path)
				if err != nil {
					t.Fatal(err)
				}
				s = fresh()
			}
			next := ask(i)
			oldParts, newParts := parts(previous), parts(next)
			if len(newParts) <= len(oldParts) {
				t.Fatalf("turn %d: 履歴が増えていない", i)
			}
			for j, p := range oldParts {
				if !reflect.DeepEqual(p, newParts[j]) {
					t.Fatalf("turn %d: キャッシュ対象の既存入力 %d が変化した", i, j)
				}
			}
			// 前回の履歴末尾と今回の履歴末尾の双方がキャッシュ境界である。
			boundaries := lookupBoundaries(next)
			if !slices.Contains(boundaries, len(oldParts)-1) || !slices.Contains(boundaries, len(newParts)-1) {
				t.Fatalf("turn %d: 前回の履歴末尾を再利用できない: %v", i, boundaries)
			}
			previous = next
		}
		time.Sleep(conversationhistory.ChunkGap)
		next := ask(10)
		for _, detail := range []string{"朝のニュース詳細", "音声セッション開始の詳細", "センサー通知の詳細"} {
			if strings.Contains(promptText(next), detail) {
				t.Fatalf("新しい会話で期限を過ぎた本文が残った: %s", detail)
			}
		}
		if !strings.Contains(promptText(next), "質問0") {
			t.Fatal("保持指定のない会話本文が消えた")
		}
		if cfg.History.Snapshot()[1].TextRecord().Text == "" {
			t.Fatal("保存済み原本が消えた")
		}
		time.Sleep(time.Minute)
		resumed := ask(11)
		afterParts, resumedParts := parts(next), parts(resumed)
		if !reflect.DeepEqual(afterParts, resumedParts[:len(afterParts)]) || !slices.Contains(lookupBoundaries(resumed), len(afterParts)-1) {
			t.Fatal("圧縮後の入力を再利用できない")
		}
	})
}
