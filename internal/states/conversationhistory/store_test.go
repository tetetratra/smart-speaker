package conversationhistory

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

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
	got := allOriginals(t, restored)
	var texts []string
	for _, r := range got {
		texts = append(texts, r.Text)
	}
	if !slices.Equal(texts, []string{"最新", "次の会話", "山です", "風景"}) || got[3].Metadata["key"] != "value" {
		t.Fatal(got)
	}
}

func TestArchiveRetryAfterActiveSaveFailed(t *testing.T) {
	store, path := newTestStore(t)
	if err := store.Append(types.ConversationRecord{ID: "1", Text: "発言"}); err != nil {
		t.Fatal(err)
	}
	// 退避ファイルだけが書けたところで履歴の更新を失敗させる。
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
		t.Fatal("未確定の退避が読み込まれました")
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

func TestOnlyExplicitWalkReadsArchive(t *testing.T) {
	store, path := newTestStore(t)
	if err := store.Append(types.ConversationRecord{ID: "1"}); err != nil {
		t.Fatal(err)
	}
	if err := store.ArchivePrefix(store.Snapshot()); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(types.ConversationRecord{ID: "2"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.archivePath(store.archive), []byte(`{"version":2,"records":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	restored, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := restored.WalkOriginals(func(r types.ConversationRecord) bool { return r.ID != "2" }); err != nil {
		t.Fatal("中断後の原本を読みました", err)
	}
	if err := restored.WalkOriginals(func(types.ConversationRecord) bool { return true }); err == nil {
		t.Fatal("退避した原本の破損を見落としました")
	}
}
