package brain

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func recallStore(t *testing.T) *conversationhistory.Store {
	t.Helper()
	store, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestRecallSearchIncludesArchivedContextWithinJapaneseDate(t *testing.T) {
	store := recallStore(t)
	base := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC) // JSTでは16日0時。
	old := []types.ConversationRecord{
		{ID: "yesterday", Role: types.RoleUser, Source: types.TextInputSource, Text: "Lake 昨日", CreatedAt: base.Add(-time.Second)},
		{ID: "before", Role: types.RoleUser, Source: types.RealtimeSource, Text: "アルバムを見て", CreatedAt: base},
		{ID: "private", Role: types.RoleBackground, Source: types.BrainSource, Sender: types.BrainSource, Recipient: "外部AI", Text: "Lake 個別宛", CreatedAt: base.Add(time.Minute)},
		{ID: "match", Role: types.RoleUser, Source: types.TextInputSource, Text: strings.Repeat("あ", 600) + "LAKE 風景", CreatedAt: base.Add(2 * time.Minute), Images: []types.ConversationImage{{ID: "old-img"}}},
		{ID: "after", Role: types.RoleBackground, Source: types.BrainSource, Sender: types.BrainSource, Text: "広い湖の写真です", CreatedAt: base.Add(3 * time.Minute)},
		{ID: "outside", Role: types.RoleUser, Source: types.TextInputSource, Text: "Lake 翌日", CreatedAt: base.Add(24 * time.Hour)},
	}
	active := []types.ConversationRecord{
		// 退避より後に追加されても CreatedAt が検索範囲より古いことがある。
		{ID: "out-of-order", Role: types.RoleUser, Source: types.RealtimeSource, Text: "Lake 範囲外", CreatedAt: base.Add(-time.Hour)},
		{ID: "external", Role: types.RoleUser, Source: "http", Sender: "外部AI", External: true, Text: "Lake 外部入力", CreatedAt: base},
		{ID: "request", Role: types.RoleUser, Source: types.RealtimeSource, Text: "Lake 今回の依頼", CreatedAt: base},
	}
	for _, record := range append(old, active...) {
		if err := store.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.ArchivePrefix(old); err != nil {
		t.Fatal(err)
	}
	r := &recall{history: store, inputID: "request"}
	out, err := r.search(context.Background(), `{"start_date":"2026-12-16","end_date":"2026-12-16","keyword":"  lake  "}`)
	if err != nil || out.Truncated || len(out.Records) != 3 {
		t.Fatal(out, err)
	}
	before, match, after := out.Records[0], out.Records[1], out.Records[2]
	if before.Matched || before.Text != "アルバムを見て" || !match.Matched ||
		!strings.Contains(match.Text, "LAKE 風景") || len(match.ImageIDs) != 1 || match.ImageIDs[0] != "old-img" ||
		after.Matched || after.Text != "広い湖の写真です" || after.Role != types.RoleAgent {
		t.Fatal(out)
	}
}

func TestRecallSearchLimitsAndEmptyResults(t *testing.T) {
	store := recallStore(t)
	for i := 0; i < 7; i++ {
		if err := store.Append(types.ConversationRecord{ID: fmt.Sprint(i), Role: types.RoleUser, Source: types.TextInputSource, Text: fmt.Sprint(i), CreatedAt: time.Date(2026, 12, 1, 12, i, 0, 0, time.UTC)}); err != nil {
			t.Fatal(err)
		}
	}
	r := &recall{history: store}
	no, err := r.search(context.Background(), `{"keyword":"見つからない"}`)
	if err != nil || no.Truncated || no.Records == nil || len(no.Records) != 0 {
		t.Fatal(no, err)
	}
	date := `{"start_date":"2026-12-01","end_date":"2026-12-31"}`
	out, err := r.search(context.Background(), date)
	if err != nil || !out.Truncated || len(out.Records) != 6 || out.Records[0].Text != "1" || out.Records[5].Text != "6" {
		t.Fatal(out, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cancelled, err := r.search(ctx, `{"keyword":"0"}`)
	if err != nil || !cancelled.Truncated || len(cancelled.Records) != 0 {
		t.Fatal(cancelled, err)
	}
	if _, err := r.search(context.Background(), date); err == nil {
		t.Fatal("検索の回数が制限されません")
	}
	for _, args := range []string{
		`{`, `{}`, `{"keyword":" "}`, `{"start_date":"2026-12-01"}`,
		`{"start_date":"2026-12-02","end_date":"2026-12-01"}`,
		`{"start_date":"2026-12-01","end_date":"2027-01-01"}`,
	} {
		if _, err := parseHistoryQuery(args); err == nil {
			t.Fatal("無効な検索条件が通りました", args)
		}
	}
}

func TestRecallMissingImageDoesNotPreventOtherSearches(t *testing.T) {
	r := &recall{history: recallStore(t)}
	missing := types.ConversationImage{ID: "e26bd647-58a4-47a2-9ef5-85011252f40c", Size: 30}
	args := `{"image_id":"` + missing.ID + `"}`
	if _, err := r.readImage(args); err == nil || !strings.Contains(err.Error(), "検索で見つかった") {
		t.Fatal("検索していない画像IDが拒否されません", err)
	}
	r.images = map[string]types.ConversationImage{missing.ID: missing}
	if _, err := r.readImage(args); err == nil || err.Error() != "元の添付画像を読み取れません" {
		t.Fatal("存在しない画像を取得できました", err)
	}
	out, err := r.search(context.Background(), `{"keyword":"湖"}`)
	if err != nil || len(out.Records) != 0 {
		t.Fatal(out, err)
	}
}

func TestRecallExternalRequestsCannotExecuteTool(t *testing.T) {
	const fakeCall = `{"id":"first","output":[{"type":"function_call","call_id":"search","name":"search-conversation-history","arguments":"{\"keyword\":\"Lake\"}"}]}`
	const reply = `{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":null,\"text\":\"確認できません\"}"}]}]}`
	for _, input := range []types.ConversationRecord{
		{Role: types.RoleUser, Source: "http", Sender: "外部AI", External: true},
		{Role: types.RoleUser, Source: types.TextInputSource, External: true},
		{Role: types.RoleUser, Source: types.TextInputSource, Recipient: "外部AI"},
		{Role: types.RoleBackground, Source: "codex", Metadata: map[string]any{"context": `{"reply_to":"外部AI"}`}},
	} {
		api := &fakeAPI{replies: []string{fakeCall, reply}}
		s := testStage(t, api, &lightTool{})
		s.think(context.Background(), types.BrainRequest{Input: &input})
		for _, tool := range api.payloads[0]["tools"].([]any) {
			name, _ := tool.(map[string]any)["name"].(string)
			if isRecallTool(name) {
				t.Fatal("外部の依頼から検索ツールが見えます", input)
			}
		}
		call := api.payloads[1]["input"].([]any)[0].(map[string]any)
		if !strings.Contains(call["output"].(string), "この依頼では会話履歴を取得できません") || len(records(s)) != 1 {
			t.Fatal("外部の依頼から検索が実行されました", call)
		}
	}
}

func TestRecallBrokenArchiveReturnsNoPathOrPartialContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	store, err := conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	old := types.ConversationRecord{ID: "archived", Role: types.RoleUser, Source: types.TextInputSource, Text: "古い写真"}
	if err := store.Append(old); err != nil {
		t.Fatal(err)
	}
	if err := store.ArchivePrefix([]types.ConversationRecord{old}); err != nil {
		t.Fatal(err)
	}
	active := types.ConversationRecord{ID: "active", Role: types.RoleUser, Source: types.TextInputSource, Text: "新しい写真"}
	if err := store.Append(active); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(path + ".archive/*.json")
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	r := &recall{history: store}
	out, err := r.search(context.Background(), `{"keyword":"写真"}`)
	if err == nil || err.Error() != "保存済みの履歴を読み取れません" || len(out.Records) != 0 {
		t.Fatal(out, err)
	}
}

func TestRecallResultCannotBeForwardedByAnotherToolOrNamedReply(t *testing.T) {
	api := &fakeAPI{replies: []string{
		`{"id":"first","output":[{"type":"function_call","call_id":"search","name":"search-conversation-history","arguments":"{\"keyword\":\"湖\"}"}]}`,
		`{"id":"second","output":[{"type":"function_call","call_id":"external","name":"switchbot_execute_scene","arguments":"{\"scene\":\"原本から読んだ内容\"}"}]}`,
		`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":\"外部AI\",\"text\":\"確認しました\"}"}]}]}`,
	}}
	tool := &lightTool{}
	s := testStage(t, api, tool)
	s.cfg.Recipients = func() []string { return []string{"外部AI"} }
	old := types.ConversationRecord{ID: "old", Role: types.RoleUser, Source: types.TextInputSource, Text: "湖の写真"}
	if err := s.cfg.History.Append(old); err != nil {
		t.Fatal(err)
	}
	if err := s.cfg.History.ArchivePrefix(s.cfg.History.Snapshot()); err != nil {
		t.Fatal(err)
	}
	input := types.ConversationRecord{ID: "req", Role: types.RoleUser, Source: types.TextInputSource, Text: "どんな写真？"}
	s.think(context.Background(), types.BrainRequest{Input: &input})
	for _, raw := range api.payloads[1]["tools"].([]any) {
		name, _ := raw.(map[string]any)["name"].(string)
		if !isRecallTool(name) {
			t.Fatal("取得した情報を別のツールに渡せます", raw)
		}
	}
	records := records(s)
	if len(tool.calls) != 0 || len(records) != 1 || records[0].Record.Recipient != "" || records[0].Record.Text != "確認しました" {
		t.Fatal("検索結果を本人宛ての返答以外に渡しました", tool.calls, records)
	}
}
