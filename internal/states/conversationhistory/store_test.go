package conversationhistory

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	types "github.com/tetetratra/smart-speaker/internal/types"
)

func newTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "conversation_history.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	return store, path
}

func TestStoreAppendAndSnapshot(t *testing.T) {
	store, _ := newTestStore(t)
	store.Append(types.ConversationRecord{ID: "1", Role: types.RoleUser, Text: "こんにちは", Metadata: map[string]any{"k": "v"}})
	store.Append(types.ConversationRecord{ID: "2", Role: types.RoleAgent, Text: "はい"})

	snapshot := store.Snapshot()
	if len(snapshot) != 2 {
		t.Fatalf("Snapshot len = %d, want 2", len(snapshot))
	}
	snapshot[0].Text = "changed"
	snapshot[0].Metadata["k"] = "changed"

	again := store.Snapshot()
	if again[0].Text != "こんにちは" {
		t.Fatalf("record text changed through snapshot: %q", again[0].Text)
	}
	if again[0].Metadata["k"] != "v" {
		t.Fatalf("metadata changed through snapshot: %v", again[0].Metadata["k"])
	}
}

func allOriginals(t *testing.T, store *Store) []types.ConversationRecord {
	t.Helper()
	var records []types.ConversationRecord
	if err := store.WalkOriginals(func(r types.ConversationRecord) bool {
		records = append(records, r)
		return true
	}); err != nil {
		t.Fatal(err)
	}
	return records
}

func TestArchiveKeepsOriginalsAcrossRestart(t *testing.T) {
	// 旧版の作業履歴から始め、2回退避したあとで通常の書き込みを行う。
	path := filepath.Join(t.TempDir(), "history.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"records":[{"ID":"1","Text":"風景","Metadata":{"key":"value"}},{"ID":"2","Text":"山です"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	first := store.Snapshot()[:1]
	if err := store.ArchivePrefix(first); err != nil {
		t.Fatal(err)
	}
	if err := store.ArchivePrefix(first); err == nil {
		t.Fatal("退避済みの範囲を重ねて退避しました")
	}
	if err := store.Append(types.ConversationRecord{ID: "3", Text: "次の会話"}); err != nil {
		t.Fatal(err)
	}
	if err := store.ArchivePrefix(store.Snapshot()[:1]); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(types.ConversationRecord{ID: "4", Text: "最新"}); err != nil {
		t.Fatal(err)
	}
	restored, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := restored.Snapshot(); len(got) != 2 || got[0].ID != "3" || got[1].ID != "4" {
		t.Fatal(got)
	}
	// 全件が同じJSONの records に入り、アーカイブ済みの記録だけ印がある。
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var disk struct {
		Version int
		Records []struct {
			ID       string
			Archived *bool `json:"archived"`
		}
	}
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	if disk.Version != archivedVersion || len(disk.Records) != 4 {
		t.Fatalf("アーカイブ後のファイル: %s", raw)
	}
	for i, wantID := range []string{"1", "2", "3", "4"} {
		record := disk.Records[i]
		if record.ID != wantID || (record.Archived != nil && *record.Archived) != (i < 2) {
			t.Fatalf("記録順かアーカイブ状態が違います: %s", raw)
		}
	}
	files, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(files) != 1 || files[0].Name() != "history.json" {
		t.Fatal("履歴が一つのファイルに収まっていません", files, err)
	}
	got := allOriginals(t, restored)
	var texts []string
	for _, r := range got {
		texts = append(texts, r.Text)
	}
	if !slices.Equal(texts, []string{"最新", "次の会話", "山です", "風景"}) || got[3].Metadata["key"] != "value" {
		t.Fatal(got)
	}
}

func TestArchiveRetryAfterSaveFailed(t *testing.T) {
	store, path := newTestStore(t)
	if err := store.Append(types.ConversationRecord{ID: "1", Text: "発言"}); err != nil {
		t.Fatal(err)
	}
	// 書き込み先と衝突させ、履歴の置き換えを失敗させる。
	if err := os.Mkdir(path+".tmp", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := store.ArchivePrefix(store.Snapshot()); err == nil {
		t.Fatal("退避が成功しました")
	}
	if len(store.Snapshot()) != 1 || len(allOriginals(t, store)) != 1 {
		t.Fatal("失敗時に履歴が変わりました")
	}
	restored, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Snapshot()) != 1 || len(allOriginals(t, restored)) != 1 {
		t.Fatal("未確定のアーカイブ状態が読み込まれました")
	}
	if err := os.Remove(path + ".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := restored.ArchivePrefix(restored.Snapshot()); err != nil {
		t.Fatal(err)
	}
	if len(restored.Snapshot()) != 0 || len(allOriginals(t, restored)) != 1 {
		t.Fatal("再試行で原本が重複または欠落しました")
	}
}

func TestWalkOriginalsUsesSnapshotInReverseInsertionOrder(t *testing.T) {
	store, _ := newTestStore(t)
	if err := store.Append(types.ConversationRecord{ID: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := store.ArchivePrefix(store.Snapshot()); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(types.ConversationRecord{ID: "recent"}); err != nil {
		t.Fatal(err)
	}
	var walked []string
	if err := store.WalkOriginals(func(r types.ConversationRecord) bool {
		walked = append(walked, r.ID)
		if r.ID == "recent" {
			// 訪問中も追記できるが、進行中の検索には現れない。
			if err := store.Append(types.ConversationRecord{ID: "new"}); err != nil {
				t.Fatal(err)
			}
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(walked, []string{"recent", "old"}) {
		t.Fatal(walked)
	}
	walked = nil
	if err := store.WalkOriginals(func(r types.ConversationRecord) bool {
		walked = append(walked, r.ID)
		return false
	}); err != nil || !slices.Equal(walked, []string{"new"}) {
		t.Fatal(walked, err)
	}
}

func TestNewStoreRejectsSegmentedDraftWithoutChangingIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	content := []byte(`{"version":2,"records":[{"ID":"1"}],"archive":"draft-segment"}`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path); err == nil || !strings.Contains(err.Error(), "分割保存形式") {
		t.Fatal("原本を別ファイルから読む形式を拒否しませんでした", err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, content) {
		t.Fatal("未対応のファイルに変更が入りました", err)
	}
}

func TestTemporaryRecordsSurviveRestartUntilNextConversation(t *testing.T) {
	s, path := newTestStore(t)
	start := time.Unix(10, 0)
	save := func(r types.ConversationRecord) {
		t.Helper()
		if err := s.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	reopen := func() {
		t.Helper()
		var err error
		s, err = NewStore(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	save(types.ConversationRecord{ID: "one", CreatedAt: start})
	save(types.ConversationRecord{ID: "unmarked", Source: "run_shell", CreatedAt: start.Add(time.Second)})
	save(types.ConversationRecord{ID: "marked", CreatedAt: start.Add(time.Minute), OmitFromPastHistory: true})
	reopen()
	got, n, boundary := s.ConversationSnapshot()
	if len(got) != 3 || !got[2].OmitFromPastHistory || n != 0 || boundary != "one" {
		t.Fatal(got, n, boundary)
	}
	save(types.ConversationRecord{ID: "next", Role: types.RoleUserPost, CreatedAt: start.Add(ChunkGap + time.Second)})
	reopen()
	got, n, boundary = s.ConversationSnapshot()
	if len(got) != 3 || n != 2 || boundary != "next" || got[1].ID != "unmarked" {
		t.Fatal(got, n, boundary)
	}
	if originals := allOriginals(t, s); len(originals) != 3 {
		t.Fatal(originals)
	}
}

func TestPassiveEventsLeaveConversationOpenUntilAnInput(t *testing.T) {
	s, _ := newTestStore(t)
	start := time.Unix(10, 0)
	for _, r := range []types.ConversationRecord{
		{ID: "first", Role: types.RoleUserPost, CreatedAt: start},
		{ID: "detail", Role: types.RoleTool, RetainTitleOnly: true, CreatedAt: start.Add(time.Second), OmitFromPastHistory: true},
		{ID: "notice", Role: types.RoleSystem, CreatedAt: start.Add(ChunkGap + time.Second)},
	} {
		if err := s.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	if got, past, boundary := s.ConversationSnapshot(); len(got) != 3 || past != 0 || boundary != "first" {
		t.Fatal(got, past, boundary)
	}
	if err := s.Append(types.ConversationRecord{ID: "next", Role: types.RoleUserPost, CreatedAt: start.Add(ChunkGap + 2*time.Second)}); err != nil {
		t.Fatal(err)
	}
	if got, past, boundary := s.ConversationSnapshot(); len(got) != 4 || past != 3 || boundary != "next" || got[1].ID != "detail" || got[1].OmitFromPastHistory || got[2].ID != "notice" {
		t.Fatal(got, past, boundary)
	} else if chunks := SplitChunks(got); len(chunks) != 2 || len(chunks[0]) != 3 {
		t.Fatal(chunks)
	}
}

func TestPastHistoryDropsOnlyDuplicatedBrainDetail(t *testing.T) {
	s, path := newTestStore(t)
	start := time.Unix(10, 0)
	save := func(r types.ConversationRecord, delta time.Duration) {
		t.Helper()
		r.CreatedAt = start.Add(delta)
		if err := s.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	brain := func(id, text string) types.ConversationRecord {
		return types.ConversationRecord{ID: id, Role: types.RoleBackground, Source: types.BrainSource, Text: text, Reference: "補足"}
	}
	spoken := func(id, reply, text string) types.ConversationRecord {
		return types.ConversationRecord{ID: id, Role: types.RoleAgent, Source: types.RealtimeSource, ResponseAuthor: types.ResponseAuthorBrain, Text: text, Metadata: map[string]any{types.BrainReplyIDMetadataKey: reply}}
	}
	save(types.ConversationRecord{ID: "first", Role: types.RoleUserPost}, 0)
	save(brain("full", "最初。 次。"), time.Second)
	save(spoken("s1", "full", "最初。"), 2*time.Second)
	save(spoken("s2", "full", "次。"), 3*time.Second)
	save(brain("partial", "同じ一次応答。 残り。"), 4*time.Second)
	save(spoken("s3", "partial", "同じ一次応答。"), 5*time.Second)
	save(types.ConversationRecord{ID: "voice", Role: types.RoleAgent, ResponseAuthor: types.ResponseAuthorRealtime, Text: "残り。"}, 6*time.Second)
	external := brain("external", "別の会話相手への返答。")
	external.Recipient = "bot"
	save(external, 7*time.Second)
	save(brain("old", "最初。 次。"), 8*time.Second)
	var err error
	if s, err = NewStore(path); err != nil {
		t.Fatal(err)
	}
	current, n, _ := s.ConversationSnapshot()
	if n != 0 || len(current) != 9 || current[1].Reference == "" {
		t.Fatal(current, n)
	}
	save(types.ConversationRecord{ID: "next", Role: types.RoleUserPost}, ChunkGap+time.Minute)
	if s, err = NewStore(path); err != nil {
		t.Fatal(err)
	}
	records, past, boundary := s.ConversationSnapshot()
	var ids []string
	for _, r := range records {
		ids = append(ids, r.ID)
	}
	want := []string{"first", "s1", "s2", "partial", "s3", "voice", "external", "old", "next"}
	if !slices.Equal(ids, want) || past != len(want)-1 || boundary != "next" || records[1].ResponseAuthor != types.ResponseAuthorBrain {
		t.Fatal(ids, past, boundary)
	}
}

func TestToolAndNotificationDetailsAreTrimmedOnlyAtConversationBoundary(t *testing.T) {
	s, path := newTestStore(t)
	first := time.Unix(10, 0)
	save := func(record types.ConversationRecord, delta time.Duration) {
		t.Helper()
		record.CreatedAt = first.Add(delta)
		if err := s.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	save(types.ConversationRecord{ID: "first", Role: types.RoleUserPost}, 0)
	save(types.ConversationRecord{ID: "old", Role: types.RoleTool, Source: "old_tool", Text: "既存の過去ログ"}, time.Second)
	save(types.ConversationRecord{ID: "new", Role: types.RoleUserPost, Text: "ユーザーの発話"}, time.Hour)
	// 以前の形式の過去履歴が同居する場合も、次の境目で遡って編集しない。
	s.records[1].Text = "既存の過去ログの詳細"
	save(types.ConversationRecord{ID: "tool", Role: types.RoleTool, Source: "list_actions", Title: "元の見出し", RetainTitleOnly: true,
		Text: "長い結果", Arguments: "引数", Output: "結果", Reference: "補足", Error: "元のエラー詳細", OmitFromPastHistory: true}, time.Hour+time.Second)
	save(types.ConversationRecord{ID: "notice", Role: types.RoleSystem, Source: "switchbot_light", Title: "明るさ 2/20", RetainTitleOnly: true,
		Text: "元の本文", Reference: "長い説明"}, time.Hour+2*time.Second)
	save(types.ConversationRecord{ID: "untitled", Role: types.RoleSystem, RetainTitleOnly: true, Text: "最初の行\n詳細"}, time.Hour+3*time.Second)
	save(types.ConversationRecord{ID: "answer", Role: types.RoleAgent, Text: "あなたへの回答\n続き"}, time.Hour+4*time.Second)
	// 記録時に付けた保持方針は再起動をまたいで残る。
	save(types.ConversationRecord{ID: "mcp", Role: types.RoleTool, Source: "playwright__browser_find", Title: "playwright__browser_find", OmitFromPastHistory: true, RetainTitleOnly: true, Text: "検索結果", Output: "結果"}, time.Hour+5*time.Second)
	var err error
	s, err = NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.ConversationSnapshot(); !got[7].OmitFromPastHistory || got[7].Output != "結果" {
		t.Fatal("未確定のMCP記録の印か詳細が変わった")
	}
	if got, _, _ := s.ConversationSnapshot(); got[3].Output != "結果" || got[4].Text != "元の本文" || got[5].Text != "最初の行\n詳細" {
		t.Fatal("現在の会話が変更された")
	}
	save(types.ConversationRecord{ID: "next", Role: types.RoleUserPost}, 2*time.Hour)
	s, err = NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got, past, id := s.ConversationSnapshot()
	if len(got) != 9 || past != 8 || id != "next" || got[1].Text != "既存の過去ログの詳細" {
		t.Fatal("境目または古い履歴が変わった")
	}
	if mcp := got[7]; mcp.Text != "playwright__browser_find" || mcp.Output != "" || mcp.OmitFromPastHistory {
		t.Fatal("確定したMCP記録に名前以外が残った")
	}
	tool := got[3]
	if tool.Text != tool.Title || tool.Title != "元の見出し" || tool.Arguments != "" || tool.Output != "" || tool.Reference != "" || tool.Error != "詳細は省略" || tool.OmitFromPastHistory {
		t.Fatal("ツールの詳細が残っているか見出しが変わった")
	}
	if got[4].Title != "明るさ 2/20" || got[4].Text != got[4].Title || got[4].Reference != "" || got[5].Text != "" || got[2].Text != "ユーザーの発話" || got[6].Text != "あなたへの回答\n続き" {
		t.Fatal("通知が短縮されていないか、会話本文が変わった")
	}
}

func TestRetentionDecisionIsIndependentOfRoleSourceAndBody(t *testing.T) {
	// 同じ種類・出どころの記録を3通りに扱えることと、タイトルを他の値から補完しないことを確認する。
	policy := func(id, title string, omit, titleOnly bool) storedRecord {
		return storedRecord{ConversationRecord: types.ConversationRecord{ID: id, Role: "independent-role", Source: "not-a-title", Title: title, Text: "本文の先頭\n続き", Arguments: "引数", Output: "結果", Reference: "補足", OmitFromPastHistory: omit, RetainTitleOnly: titleOnly}}
	}
	got := pastConversation([]storedRecord{policy("full", "見出し", false, false), policy("compact", "完成済みの見出し", false, true), policy("drop", "一時情報", true, false), policy("empty", "", true, true)})
	if len(got) != 3 || got[0].Text != "本文の先頭\n続き" || got[1].ID != "compact" || got[1].Text != "完成済みの見出し" || got[2].ID != "empty" || got[2].Text != "" {
		t.Fatalf("保持方針どおりでない: %+v", got)
	}
	for _, r := range got[1:] {
		if r.Arguments != "" || r.Output != "" || r.Reference != "" || r.OmitFromPastHistory || r.RetainTitleOnly {
			t.Fatalf("確定後も詳細か印が残った: %+v", r)
		}
	}
}
