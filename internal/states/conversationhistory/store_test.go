package conversationhistory

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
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
	store.Append(types.ConversationInput{ID: "1", Role: types.RoleUser, Record: types.ConversationRecord{Text: "こんにちは"}})
	store.Append(types.ConversationInput{ID: "2", Role: types.RoleAgent, Record: types.ConversationRecord{Text: "はい"}})

	snapshot := store.Snapshot()
	if len(snapshot) != 2 {
		t.Fatalf("Snapshot len = %d, want 2", len(snapshot))
	}
	snapshot[0].Record = types.ConversationRecord{Text: "changed"}

	again := store.Snapshot()
	if again[0].TextRecord().Text != "こんにちは" {
		t.Fatalf("record text changed through snapshot: %q", again[0].TextRecord().Text)
	}
}

func allOriginals(t *testing.T, store *Store) []types.ConversationInput {
	t.Helper()
	var records []types.ConversationInput
	if err := store.WalkOriginals(func(r types.ConversationInput) bool {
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
	if err := store.Append(types.ConversationInput{ID: "3", Record: types.ConversationRecord{Text: "次の会話"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.ArchivePrefix(store.Snapshot()[:1]); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(types.ConversationInput{ID: "4", Record: types.ConversationRecord{Text: "最新"}}); err != nil {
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
			Input    struct{ ID string }
			Archived *bool `json:"archived"`
		}
	}
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	if disk.Version != mediaVersion || len(disk.Records) != 4 {
		t.Fatalf("アーカイブ後のファイル: %s", raw)
	}
	for i, wantID := range []string{"1", "2", "3", "4"} {
		record := disk.Records[i]
		if record.Input.ID != wantID || (record.Archived != nil && *record.Archived) != (i < 2) {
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
		texts = append(texts, r.TextRecord().Text)
	}
	if !slices.Equal(texts, []string{"最新", "次の会話", "山です", "風景"}) {
		t.Fatal(got)
	}
}

func TestArchiveRetryAfterSaveFailed(t *testing.T) {
	store, path := newTestStore(t)
	if err := store.Append(types.ConversationInput{ID: "1", Record: types.ConversationRecord{Text: "発言"}}); err != nil {
		t.Fatal(err)
	}
	// 保存ファイルを置き換えられない状態にし、履歴の永続化を失敗させる。
	restore := blockHistoryReplace(t, path)
	if err := store.ArchivePrefix(store.Snapshot()); err == nil {
		t.Fatal("退避が成功しました")
	}
	if len(store.Snapshot()) != 1 || len(allOriginals(t, store)) != 1 {
		t.Fatal("失敗時に履歴が変わりました")
	}
	restore()
	restored, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored.Snapshot()) != 1 || len(allOriginals(t, restored)) != 1 {
		t.Fatal("未確定のアーカイブ状態が読み込まれました")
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
	if err := store.Append(types.ConversationInput{ID: "old", Record: types.ConversationRecord{}}); err != nil {
		t.Fatal(err)
	}
	if err := store.ArchivePrefix(store.Snapshot()); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(types.ConversationInput{ID: "recent", Record: types.ConversationRecord{}}); err != nil {
		t.Fatal(err)
	}
	var walked []string
	if err := store.WalkOriginals(func(r types.ConversationInput) bool {
		walked = append(walked, r.ID)
		if r.ID == "recent" {
			// 訪問中も追記できるが、進行中の検索には現れない。
			if err := store.Append(types.ConversationInput{ID: "new", Record: types.ConversationRecord{}}); err != nil {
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
	if err := store.WalkOriginals(func(r types.ConversationInput) bool {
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

func TestLegacyOmissionFlagDoesNotDropRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	raw := `{"version":1,"records":[{"ID":"old","CreatedAt":"2026-12-20T00:00:00Z"},{"ID":"formerly-omitted","Text":"結果を残す","CreatedAt":"2026-12-20T00:01:00Z","omit_from_past_history":true}]}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Append(types.ConversationInput{ID: "next", Role: types.RoleUserPost, CreatedAt: time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC), Record: types.ConversationRecord{}}); err != nil {
		t.Fatal(err)
	}
	s, err = NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got, past, boundary := s.ConversationSnapshot()
	if len(got) != 3 || past != 2 || boundary != "next" || got[1].ID != "formerly-omitted" || got[1].TextRecord().Text != "結果を残す" {
		t.Fatal(got, past, boundary)
	}
}

func TestPassiveEventsLeaveConversationOpenUntilAnInput(t *testing.T) {
	s, _ := newTestStore(t)
	start := time.Unix(10, 0)
	for _, r := range []types.ConversationInput{
		{ID: "first", Role: types.RoleUserPost, CreatedAt: start, Record: types.ConversationRecord{}},
		{ID: "detail", Role: types.RoleTool, CreatedAt: start.Add(time.Second), Record: types.ConversationRecord{}},
		{ID: "notice", Role: types.RoleSystem, CreatedAt: start.Add(ChunkGap + time.Second), Record: types.ConversationRecord{}},
	} {
		if err := s.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	if got, past, boundary := s.ConversationSnapshot(); len(got) != 3 || past != 0 || boundary != "first" {
		t.Fatal(got, past, boundary)
	}
	if err := s.Append(types.ConversationInput{ID: "next", Role: types.RoleUserPost, CreatedAt: start.Add(ChunkGap + 2*time.Second), Record: types.ConversationRecord{}}); err != nil {
		t.Fatal(err)
	}
	if got, past, boundary := s.ConversationSnapshot(); len(got) != 4 || past != 3 || boundary != "next" || got[1].ID != "detail" || got[2].ID != "notice" {
		t.Fatal(got, past, boundary)
	} else if chunks := SplitChunks(got); len(chunks) != 2 || len(chunks[0]) != 3 {
		t.Fatal(chunks)
	}
}

func TestPastHistoryKeepsBrainRecordEvenIfSpoken(t *testing.T) {
	s, path := newTestStore(t)
	start := time.Unix(10, 0)
	save := func(r types.ConversationInput, delta time.Duration) {
		t.Helper()
		r.CreatedAt = start.Add(delta)
		if err := s.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	brain := func(id, text string) types.ConversationInput {
		return types.ConversationInput{ID: id, Role: types.RoleBackground, Source: types.BrainSource, Record: types.ConversationRecord{Text: text}}
	}
	spoken := func(id, reply, text string) types.ConversationInput {
		return types.ConversationInput{ID: id, Role: types.RoleAgent, Source: types.RealtimeSource, Record: types.ConversationRecord{Text: text}}
	}
	save(types.ConversationInput{ID: "first", Role: types.RoleUserPost, Record: types.ConversationRecord{}}, 0)
	save(brain("full", "最初。 次。"), time.Second)
	save(spoken("s1", "full", "最初。"), 2*time.Second)
	save(spoken("s2", "full", "次。"), 3*time.Second)
	save(brain("partial", "同じ一次応答。 残り。"), 4*time.Second)
	save(spoken("s3", "partial", "同じ一次応答。"), 5*time.Second)
	save(types.ConversationInput{ID: "voice", Role: types.RoleAgent, Record: types.ConversationRecord{Text: "残り。"}}, 6*time.Second)
	external := brain("external", "別の会話相手への返答。")
	external.Recipient = "bot"
	save(external, 7*time.Second)
	save(brain("old", "最初。 次。"), 8*time.Second)
	var err error
	if s, err = NewStore(path); err != nil {
		t.Fatal(err)
	}
	current, n, _ := s.ConversationSnapshot()
	if n != 0 || len(current) != 9 {
		t.Fatal(current, n)
	}
	save(types.ConversationInput{ID: "next", Role: types.RoleUserPost, Record: types.ConversationRecord{}}, ChunkGap+time.Minute)
	if s, err = NewStore(path); err != nil {
		t.Fatal(err)
	}
	records, past, boundary := s.ConversationSnapshot()
	var ids []string
	for _, r := range records {
		ids = append(ids, r.ID)
	}
	want := []string{"first", "full", "s1", "s2", "partial", "s3", "voice", "external", "old", "next"}
	if !slices.Equal(ids, want) || past != len(want)-1 || boundary != "next" {
		t.Fatal(ids, past, boundary)
	}
}

func TestModelHistoryOmitsPastDetailsWithoutChangingOriginals(t *testing.T) {
	s, path := newTestStore(t)
	first := time.Unix(10, 0)
	save := func(record types.ConversationInput, delta time.Duration, titleOnly bool) {
		t.Helper()
		record.CreatedAt = first.Add(delta)
		record.RetainTitleOnly = titleOnly
		if _, err := s.AppendToConversation(record); err != nil {
			t.Fatal(err)
		}
	}
	save(types.ConversationInput{ID: "first", Role: types.RoleUserPost, Record: types.ConversationRecord{}}, 0, false)
	save(types.ConversationInput{ID: "old", Role: types.RoleTool, Source: "old_tool", Record: types.ConversationRecord{Text: "既存の過去ログ"}}, time.Second, false)
	save(types.ConversationInput{ID: "new", Role: types.RoleUserPost, Record: types.ConversationRecord{Text: "ユーザーの発話"}}, time.Hour, false)
	// 以前の形式の過去履歴が同居する場合も、次の境目で遡って編集しない。
	s.records[1].Input.Record = types.ConversationRecord{Text: "既存の過去ログの詳細"}
	save(types.ConversationInput{ID: "tool", Role: types.RoleTool, Source: "list_actions", Title: "元の見出し", Error: "失敗", Record: types.ConversationRecord{Text: "長い結果"}}, time.Hour+time.Second, true)
	save(types.ConversationInput{ID: "notice", Role: types.RoleSystem, Source: "switchbot_light", Title: "明るさ 2/20", Record: types.ConversationRecord{Text: "元の本文"}}, time.Hour+2*time.Second, true)
	save(types.ConversationInput{ID: "untitled", Role: types.RoleSystem, Record: types.ConversationRecord{Text: "最初の行\n詳細"}}, time.Hour+3*time.Second, true)
	save(types.ConversationInput{ID: "answer", Role: types.RoleAgent, Record: types.ConversationRecord{Text: "あなたへの回答\n続き"}}, time.Hour+4*time.Second, false)
	// 記録時に付けた保持方針は再起動をまたいで残る。
	save(types.ConversationInput{ID: "mcp", Role: types.RoleTool, Source: "playwright__browser_find", Title: "playwright__browser_find", Record: types.ConversationRecord{Text: "検索結果"}}, time.Hour+5*time.Second, true)
	var err error
	s, err = NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, _, _ := s.ModelConversationSnapshot(); !got[7].RetainTitleOnly || got[7].TextRecord().Text != "検索結果" {
		t.Fatal("未確定のMCP記録の印か詳細が変わった")
	}
	if got, _, _ := s.ModelConversationSnapshot(); got[3].TextRecord().Text != "長い結果" || got[4].TextRecord().Text != "元の本文" || got[5].TextRecord().Text != "最初の行\n詳細" {
		t.Fatal("現在の会話が変更された")
	}
	save(types.ConversationInput{ID: "next", Role: types.RoleUserPost, Record: types.ConversationRecord{}}, 8*time.Hour, false)
	s, err = NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	originals, past, id := s.ConversationSnapshot()
	if len(originals) != 9 || past != 8 || id != "next" || originals[3].TextRecord().Text != "長い結果" || originals[3].Error != "失敗" || originals[4].TextRecord().Text != "元の本文" || originals[5].TextRecord().Text != "最初の行\n詳細" || originals[7].TextRecord().Text != "検索結果" {
		t.Fatal("再起動後に原本の詳細が失われた", originals)
	}
	got, past, id := s.ModelConversationSnapshot()
	if len(got) != 9 || past != 8 || id != "next" || got[1].TextRecord().Text != "既存の過去ログの詳細" {
		t.Fatal("境目または古い履歴が変わった")
	}
	if mcp := got[7]; mcp.Title != "playwright__browser_find" || mcp.TextRecord().Text != "" || !mcp.RetainTitleOnly {
		t.Fatal("確定したMCP記録に名前以外が残った")
	}
	tool := got[3]
	if tool.TextRecord().Text != "" || tool.Title != "元の見出し" || tool.Error != "" || !tool.RetainTitleOnly {
		t.Fatal("ツールの詳細が残っているか見出しが変わった")
	}
	if got[4].Title != "明るさ 2/20" || got[4].TextRecord().Text != "" || got[5].TextRecord().Text != "" || got[2].TextRecord().Text != "ユーザーの発話" || got[6].TextRecord().Text != "あなたへの回答\n続き" {
		t.Fatal("通知が短縮されていないか、会話本文が変わった")
	}
}

func TestRetentionDecisionIsIndependentOfRoleSourceAndBody(t *testing.T) {
	// 同じ種類・出どころの記録を2通りに扱えることと、タイトルを他の値から補完しないことを確認する。
	policy := func(id, title string, titleOnly bool) types.ConversationInput {
		return types.ConversationInput{ID: id, Role: "independent-role", Source: "not-a-title", Title: title, Record: types.ConversationRecord{Text: "本文の先頭\n続き"}, ConversationFlags: types.ConversationFlags{RetainTitleOnly: titleOnly}}
	}
	got := []types.ConversationInput{policy("full", "見出し", false), policy("compact", "完成済みの見出し", true), policy("empty", "", true)}
	omitPastDetails(got, time.Now())
	if len(got) != 3 || got[0].TextRecord().Text != "本文の先頭\n続き" || got[1].ID != "compact" || got[1].Title != "完成済みの見出し" || got[1].TextRecord().Text != "" || got[2].ID != "empty" || got[2].TextRecord().Text != "" {
		t.Fatalf("保持方針どおりでない: %+v", got)
	}
	for _, r := range got[1:] {
		if !r.RetainTitleOnly {
			t.Fatalf("確定後に詳細が残ったか印が消えた: %+v", r)
		}
	}
}

func TestPreviousV3HistoryKeepsTextErrorAndMediaButDoesNotRewriteRemovedFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	const previous = `{"version":3,"current_conversation_start_id":"tool","records":[{"input":{"ID":"tool","Title":"天気","Metadata":{"not_for_history":true},"record":{"kind":"text","Text":"web_search: {} → 結果","Error":"失敗","GenerationID":12,"CallID":"call-123","Arguments":"{}","Output":"結果"}}},{"input":{"ID":"media","record":{"kind":"media","mediaId":"old-photo","mediaType":"image/png","sizeBytes":8}}}]}`
	if err := os.WriteFile(path, []byte(previous), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	rows, past, boundary := store.ConversationSnapshot()
	if len(rows) != 2 || past != 0 || boundary != "tool" || rows[0].TextRecord().Text != "web_search: {} → 結果" || rows[0].Error != "失敗" ||
		!rows[1].RetainTitleOnly || rows[1].Record != (types.ConversationMediaRecord{MediaID: "old-photo", MediaType: "image/png", SizeBytes: 8}) {
		t.Fatal(rows, past, boundary)
	}
	if err := store.Append(types.ConversationInput{ID: "new", Record: types.ConversationRecord{Text: "追加"}}); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"Metadata", "GenerationID", "CallID", "Arguments", "Output"} {
		if bytes.Contains(updated, []byte(`"`+key+`"`)) {
			t.Errorf("廃止したフィールド %s が保存された", key)
		}
	}
}

func TestOldReferenceIsReadAsSeparateRecordWithoutChangingBoundaryOrArchive(t *testing.T) {
	for name, fixture := range map[string]string{
		"v2": `{"version":2,"current_conversation_start_id":"new","records":[{"ID":"old","Archived":true,"Text":"元の返答","Reference":"古い補足"},{"ID":"new","Text":"今の返答","Reference":"今の補足"}]}`,
		"v3": `{"version":3,"current_conversation_start_id":"new","records":[{"archived":true,"input":{"ID":"old","record":{"kind":"text","Text":"元の返答","Reference":"古い補足"}}},{"input":{"ID":"new","record":{"kind":"text","Text":"今の返答","Reference":"今の補足"}}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "history.json")
			if err := os.WriteFile(path, []byte(fixture), 0600); err != nil {
				t.Fatal(err)
			}
			open := func() *Store {
				t.Helper()
				s, err := NewStore(path)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			check := func(s *Store, n int) {
				t.Helper()
				rows, past, start := s.ConversationSnapshot()
				if len(rows) != n || past != 0 || start != "new" || rows[0].TextRecord().Text != "今の返答" ||
					rows[1].ID != "new/reference" || rows[1].TextRecord().Text != "今の補足" || rows[1].Title != "補足（読み上げない）" {
					t.Fatal(rows, past, start)
				}
				if len(s.records) != n+2 || !s.records[1].Archived || s.records[1].Input.ID != "old/reference" ||
					s.records[1].Input.TextRecord().Text != "古い補足" {
					t.Fatal(s.records)
				}
			}
			store := open()
			check(store, 2)
			if err := store.Append(types.ConversationInput{ID: "more", Record: types.ConversationRecord{Text: "追記"}}); err != nil {
				t.Fatal(err)
			}
			check(open(), 3)
		})
	}
}

// 仮想時計で境界の1ns前・ちょうど・1ns後を、両方の公開読み出しから確かめる。
func TestModelHistoryRequiresPastFlagAndSixHours(t *testing.T) {
	for _, age := range []time.Duration{-time.Hour, 6*time.Hour - time.Nanosecond, 6 * time.Hour, 6*time.Hour + time.Nanosecond} {
		for _, past := range []bool{false, true} {
			for _, flag := range []bool{false, true} {
				for _, pending := range []bool{false, true} {
					name := fmt.Sprintf("age=%s/past=%t/flag=%t/pending=%t", age, past, flag, pending)
					t.Run(name, func(t *testing.T) {
						synctest.Test(t, func(t *testing.T) {
							now := time.Now()
							store, path := newTestStore(t)
							original := types.ConversationInput{ID: "record", CreatedAt: now.Add(-age), Role: types.RoleTool, Source: "arbitrary", Title: "見出し", Error: "失敗の詳細", Record: types.ConversationRecord{Text: "本文"}, ConversationFlags: types.ConversationFlags{RetainTitleOnly: flag}}
							if err := store.Append(original); err != nil {
								t.Fatal(err)
							}
							next := types.ConversationInput{ID: "next", Role: types.RoleUserPost, CreatedAt: original.CreatedAt.Add(max(ChunkGap, age)), Record: types.ConversationRecord{Text: "次の質問"}}
							if past && !pending {
								if err := store.Append(next); err != nil {
									t.Fatal(err)
								}
							}
							before, err := os.ReadFile(path)
							if err != nil {
								t.Fatal(err)
							}
							var got []types.ConversationInput
							var count int
							var start string
							if pending {
								if !past {
									next.CreatedAt = original.CreatedAt.Add(ChunkGap - time.Nanosecond)
								}
								got, count, start = store.ModelConversationSnapshotForInput(next)
							} else {
								got, count, start = store.ModelConversationSnapshot()
							}
							wantCount, wantStart := 0, original.ID
							if past {
								wantCount, wantStart = 1, next.ID
							}
							if count != wantCount || start != wantStart {
								t.Fatalf("会話境界: %d %s", count, start)
							}
							want := original
							if past && flag && age >= 6*time.Hour {
								want.Record = types.ConversationRecord{}
								want.Error = ""
							}
							if !reflect.DeepEqual(got[0], want) {
								t.Fatalf("読み出し=%+v、期待=%+v", got[0], want)
							}
							for _, open := range []bool{false, true} {
								if open {
									store, err = NewStore(path)
									if err != nil {
										t.Fatal(err)
									}
								}
								if !reflect.DeepEqual(store.Snapshot()[0], original) {
									t.Fatal("画面用原本が変わった")
								}
								if err := store.WalkOriginals(func(row types.ConversationInput) bool {
									if row.ID == original.ID && !reflect.DeepEqual(row, original) {
										t.Fatal("検索用原本が変わった")
									}
									return true
								}); err != nil {
									t.Fatal(err)
								}
							}
							after, err := os.ReadFile(path)
							if err != nil || !bytes.Equal(before, after) {
								t.Fatal("保存ファイルが変わった", err)
							}
						})
					})
				}
			}
		}
	}
}

// blockHistoryReplace は保存済みのファイルを一時的に退避し、保存先にディレクトリを置いて置き換えを失敗させる。
// 一時ファイルの命名規則に依存せず、実際のファイル保存経路で失敗を再現する。
func blockHistoryReplace(t *testing.T, path string) func() {
	t.Helper()
	backup := path + ".backup"
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(backup, path); err != nil {
			t.Fatal(err)
		}
	}
}
