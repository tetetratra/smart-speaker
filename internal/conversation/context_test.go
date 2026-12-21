package conversation

import (
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestRestoreKeepsAllRecordsAndMemory(t *testing.T) {
	records := []types.ConversationInput{{ID: "old", Record: types.ConversationRecord{Text: strings.Repeat("古い", 100)}}, {ID: "new", Record: types.ConversationRecord{Text: "最後の依頼"}}}
	got := RestoreContext(records, []string{"長期メモリ"})
	if !strings.Contains(got, "古い") || !strings.Contains(got, "最後の依頼") || !strings.Contains(got, "- 長期メモリ") {
		t.Fatal(got)
	}
	// 変わりにくい長期メモリを先に置く。
	if strings.Index(got, "## 長期メモリ") > strings.Index(got, "## 過去の会話") {
		t.Fatalf("長期メモリが過去の会話より後ろにあります: %s", got)
	}
}

func TestRestoreWritesOneLinePerRecordWithoutInternalFields(t *testing.T) {
	at := time.Date(2026, 11, 20, 1, 15, 30, 0, time.UTC)
	records := []types.ConversationInput{
		{ID: "3/item_a", Role: types.RoleUser, Source: "realtime", CreatedAt: at, Record: types.ConversationRecord{GenerationID: 12, Text: "今日の予定は？"}},
		{ID: "post", Role: types.RoleUserPost, Source: types.TextInputSource, CreatedAt: at, Record: types.ConversationRecord{Text: "写真を見て"}},
		{ID: "3/tool/c", Role: types.RoleTool, Source: "list_events", CreatedAt: at, Record: types.ConversationRecord{Text: "list_events: {} → 歯医者", CallID: "c"}},
		{ID: "x", Role: types.RoleBackground, Source: "web_search", CreatedAt: at, Record: types.ConversationRecord{Text: "調べた結果"}},
	}
	got := RestoreContext(records, nil)
	for _, want := range []string{
		"[11/20 10:15] user: 今日の予定は？\n",
		"[11/20 10:15] user_post(text_input): 写真を見て\n",
		"- user_post:",
		"[11/20 10:15] tool: list_events: {} → 歯医者\n",
		"[11/20 10:15] background(web_search): 調べた結果\n",
		"- background:", // 凡例
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q がありません: %s", want, got)
		}
	}
	for _, unwanted := range []string{"item_a", "GenerationID", "## 長期メモリ"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("%q が含まれています: %s", unwanted, got)
		}
	}
}

func TestRestoreIsEmptyWithoutRecordsAndMemory(t *testing.T) {
	if got := RestoreContext(nil, nil); got != "" {
		t.Fatal(got)
	}
}

func TestRestoreDoesNotIncludeUnspokenGeneratedText(t *testing.T) {
	got := RestoreContext([]types.ConversationInput{{Role: types.RoleAgent, Metadata: map[string]any{"generated_text": "まだ話していない"}, Record: types.ConversationRecord{Text: "実際に話した"}}}, nil)
	if !strings.Contains(got, "実際に話した") || strings.Contains(got, "まだ話していない") {
		t.Fatal(got)
	}
}

func TestHistoryBytesCountsRestoredRecords(t *testing.T) {
	records := []types.ConversationInput{{ID: "a", Metadata: map[string]any{"generated_text": strings.Repeat("長い", 100)}, Record: types.ConversationRecord{Text: "こんにちは"}}, {ID: "b", Record: types.ConversationRecord{Text: "ありがとう"}}}
	_, lines, _ := strings.Cut(RestoreContext(records, nil), historyLegend+"\n")
	if got, want := HistoryBytes(records), len(lines); got != want {
		t.Fatalf("HistoryBytes() = %d, want %d", got, want)
	}
	if got := HistoryBytes(nil); got != 0 {
		t.Fatalf("HistoryBytes(nil) = %d, want 0", got)
	}
}

func TestReferenceIsContextAndCountsTowardHistorySize(t *testing.T) {
	record := types.ConversationInput{Role: types.RoleBackground, Record: types.ConversationRecord{Text: "読めるよ。", Reference: "補足の文章"}}
	context := ContextRecord(record)
	if !strings.Contains(context, "補足（読み上げない）: 補足の文章") {
		t.Fatal(context)
	}
	without := record
	{
		body := without.TextRecord()
		body.Reference = ""
		without.Record = body
	}
	if HistoryBytes([]types.ConversationInput{record}) <= HistoryBytes([]types.ConversationInput{without}) {
		t.Fatal("補足も履歴の容量に含める必要があります")
	}
}

func TestRecordIncludesTitleWithOrWithoutBody(t *testing.T) {
	record := types.ConversationInput{Role: types.RoleBackground, Source: "shell", Title: "shell_result", Record: types.ConversationRecord{Text: "元のシェル出力"}}
	current := ContextRecord(record)
	if !strings.Contains(current, `background(shell) 見出し="shell_result": 元のシェル出力`) {
		t.Fatal(current)
	}
	{
		body := record.TextRecord()
		body.Text = ""
		record.Record = body
	}
	past := ContextRecord(record)
	if !strings.HasSuffix(past, `background(shell) 見出し="shell_result"`) || strings.Count(past, "shell_result") != 1 {
		t.Fatal(past)
	}
}
