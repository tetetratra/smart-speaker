package brain

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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
		{ID: "yesterday", Role: types.RoleUser, Source: types.TextInputSource, Text: "前日の発言", CreatedAt: base.Add(-time.Second)},
		{ID: "before", Role: types.RoleUser, Source: types.RealtimeSource, Text: "アルバムを見て", CreatedAt: base},
		{ID: "private", Role: types.RoleBackground, Source: types.BrainSource, Sender: types.BrainSource, Recipient: "外部AI", Text: "個別宛", CreatedAt: base.Add(time.Minute)},
		{ID: "match", Role: types.RoleUserPost, Source: types.TextInputSource, Text: "湖の風景を撮ったよ", CreatedAt: base.Add(2 * time.Minute), Images: []types.ConversationImage{{ID: "old-img"}}},
		{ID: "after", Role: types.RoleBackground, Source: types.BrainSource, Sender: types.BrainSource, Text: "広い湖の写真です", CreatedAt: base.Add(9 * time.Minute)},
		{ID: "outside", Role: types.RoleUser, Source: types.TextInputSource, Text: "翌日の発言", CreatedAt: base.Add(24 * time.Hour)},
	}
	active := []types.ConversationRecord{
		// 退避より後に追加されても CreatedAt が検索範囲より古いことがある。
		{ID: "out-of-order", Role: types.RoleUser, Source: types.RealtimeSource, Text: "範囲外", CreatedAt: base.Add(-time.Hour)},
		{ID: "external", Role: types.RoleUserPost, Source: "http", Sender: "外部AI", External: true, Text: "外部入力", CreatedAt: base},
		{ID: "middle", Role: types.RoleUser, Source: types.TextInputSource, Text: "場所はまた今度教えるね", CreatedAt: base.Add(5 * time.Minute)},
		{ID: "request", Role: types.RoleUser, Source: types.RealtimeSource, Text: "今回の依頼", CreatedAt: base},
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
	out, err := r.search(context.Background(), `{"start":"2026-12-16","end":"2026-12-16"}`)
	if err != nil || len(out.Records) != 4 {
		t.Fatal(out, err)
	}
	before, photo, middle, after := out.Records[0], out.Records[1], out.Records[2], out.Records[3]
	if before.Text != "アルバムを見て" || photo.Text != "湖の風景を撮ったよ" ||
		len(photo.ImageIDs) != 1 || photo.ImageIDs[0] != "old-img" ||
		middle.Text != "場所はまた今度教えるね" ||
		after.Text != "広い湖の写真です" || after.Role != types.RoleAgent {
		t.Fatal(out)
	}
}

func TestRecallClockRangeExcludesOtherTurnsOnSameDay(t *testing.T) {
	store := recallStore(t)
	base := time.Date(2026, 12, 16, 12, 30, 0, 0, time.UTC) // JST 21:30。
	for _, event := range []struct {
		at   time.Time
		text string
	}{
		{base.Add(-time.Nanosecond), "開始直前"},
		{base, "開始ちょうど"},
		{base.Add(30 * time.Second), "範囲内"},
		{base.Add(time.Minute - time.Nanosecond), "終了直前"},
		{base.Add(time.Minute), "終了ちょうど"},
	} {
		if err := store.Append(types.ConversationRecord{ID: event.text, Role: types.RoleUser, Source: types.TextInputSource, Text: event.text, CreatedAt: event.at}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.ArchivePrefix(store.Snapshot()); err != nil {
		t.Fatal(err)
	}
	r := &recall{history: store}
	for _, query := range []string{
		`{"start":"2026-12-16T21:30","end":"2026-12-16T21:31:00"}`,
		`{"start":"2026-12-16T07:30:00-05:00","end":"2026-12-16T12:31:00Z"}`,
	} {
		out, err := r.search(context.Background(), query)
		if err != nil || len(out.Records) != 3 || out.Records[0].Text != "開始ちょうど" ||
			out.Records[1].Text != "範囲内" || out.Records[2].Text != "終了直前" {
			t.Fatal(out, err)
		}
	}
	wholeEndDay, err := r.search(context.Background(), `{"start":"2026-12-16T21:30","end":"2026-12-16"}`)
	if err != nil || len(wholeEndDay.Records) != 4 || wholeEndDay.Records[3].Text != "終了ちょうど" {
		t.Fatal(wholeEndDay, err)
	}
}

const decemberDateRange = `{"start":"2026-12-01","end":"2026-12-31"}`

func TestRecallReturnsEntireDateRangeInOrder(t *testing.T) {
	store := recallStore(t)
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	const n = 52
	body := strings.Repeat("あ", 4000)
	for i := n - 1; i >= 0; i-- { // 追加順とは逆の時刻順。
		at := base.AddDate(0, 0, i)
		if err := store.Append(types.ConversationRecord{ID: fmt.Sprint(i), Role: types.RoleUser, Source: types.TextInputSource, Text: fmt.Sprint(i) + body, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.ArchivePrefix(store.Snapshot()); err != nil {
		t.Fatal(err)
	}
	const span = `{"start":"2026-12-01","end":"2027-12-31"}`
	r := &recall{history: store}
	no, err := r.search(context.Background(), `{"start":"2026-11-30","end":"2026-11-30"}`)
	if err != nil || no.Records == nil || len(no.Records) != 0 {
		t.Fatal(no, err)
	}
	for range 4 {
		out, err := r.search(context.Background(), span)
		if err != nil || len(out.Records) != n {
			t.Fatal("日付範囲内の発言がすべて返っていません", len(out.Records), err)
		}
		for i, row := range out.Records {
			if row.Text != fmt.Sprint(i)+body {
				t.Fatal("日時順が違うか本文が省略されています", i, row.At, len(row.Text))
			}
		}
	}

	for _, args := range []string{
		`{`, `{}`, `{"start":"2026-12-01"}`,
		`{"start":"2026-12-02","end":"2026-12-01"}`,
		`{"start":"2026-12-16T07:30:00-05:00","end":"2026-12-16T12:30:00Z"}`,
		`{"start":"2026-12-16T21:31","end":"2026-12-16T21:30"}`,
		`{"start":"2026-12-16T24:30","end":"2026-12-17"}`,
		`{"start":"2026-12-16","end":"2026-12-16T21:60"}`,
		`{"start":"2026-02-30","end":"2026-12-16"}`,
		`{"start":"2026-12-01","end":"2026-12-01","extra":"入力"}`,
	} {
		if _, err := parseHistoryQuery(args); err == nil {
			t.Fatal("無効な検索条件が通りました", args)
		}
	}
}

func TestRecallMissingImageDoesNotPreventOtherSearches(t *testing.T) {
	r := &recall{history: recallStore(t)}
	missing := types.ConversationImage{ID: "e26bd647-58a4-47a2-9ef5-85011252f40c", Size: 30}
	args := `{"image_ids":["` + missing.ID + `"]}`
	if _, err := r.readImages(args); err == nil || !strings.Contains(err.Error(), "検索で見つかった") {
		t.Fatal("検索していない画像IDが拒否されません", err)
	}
	r.images = map[string]types.ConversationImage{missing.ID: missing}
	if _, err := r.readImages(args); err == nil || err.Error() != "元の添付画像を読み取れません" {
		t.Fatal("存在しない画像を取得できました", err)
	}
	out, err := r.search(context.Background(), decemberDateRange)
	if err != nil || len(out.Records) != 0 {
		t.Fatal(out, err)
	}
}

func TestRecallExternalRequestsCannotExecuteTool(t *testing.T) {
	const fakeCall = `{"id":"first","output":[{"type":"function_call","call_id":"search","name":"search-conversation-history","arguments":"{\"start\":\"2026-12-01\",\"end\":\"2026-12-31\"}"}]}`
	const reply = `{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":null,\"text\":\"確認できません\"}"}]}]}`
	for _, input := range []types.ConversationRecord{
		{Role: types.RoleUser, Source: "http", Sender: "外部AI", External: true},
		{Role: types.RoleUserPost, Source: "http", Sender: "外部AI", External: true},
		{Role: types.RoleUserPost, Source: types.TextInputSource, External: true},
		{Role: types.RoleUserPost, Source: types.TextInputSource, Recipient: "外部AI"},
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

type cancelDuringRecall struct {
	context.Context
	cancel  context.CancelFunc
	checked bool
}

func (c *cancelDuringRecall) Err() error {
	if c.checked {
		c.cancel()
	}
	c.checked = true
	return c.Context.Err()
}

func TestRecallCancellationReturnsNoPartialContentOrImageAccess(t *testing.T) {
	store := recallStore(t)
	old := []types.ConversationRecord{
		{ID: "archived", Role: types.RoleUser, Source: types.TextInputSource, Text: "古い写真", CreatedAt: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)},
		{ID: "latest", Role: types.RoleUser, Source: types.TextInputSource, Text: "新しい写真", CreatedAt: time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC), Images: []types.ConversationImage{{ID: "photo"}}},
	}
	for _, record := range old {
		if err := store.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.ArchivePrefix(old); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &recall{history: store}
	// 1件読んだところでキャンセルし、読みかけの本文も画像への参照も返さない。
	out, err := r.search(&cancelDuringRecall{Context: ctx, cancel: cancel}, decemberDateRange)
	if err == nil || ctx.Err() != context.Canceled || len(out.Records) != 0 || len(r.images) != 0 {
		t.Fatal(out, r.images, err)
	}
}

func TestRecallResultCannotBeForwardedByAnotherToolOrNamedReply(t *testing.T) {
	api := &fakeAPI{replies: []string{
		`{"id":"first","output":[{"type":"function_call","call_id":"search","name":"search-conversation-history","arguments":"{\"start\":\"2026-12-01\",\"end\":\"2026-12-31\"}"}]}`,
		`{"id":"second","output":[{"type":"function_call","call_id":"external","name":"switchbot_execute_scene","arguments":"{\"scene\":\"原本から読んだ内容\"}"}]}`,
		`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":\"外部AI\",\"text\":\"確認しました\"}"}]}]}`,
	}}
	tool := &lightTool{}
	s := testStage(t, api, tool)
	s.cfg.Recipients = func() []string { return []string{"外部AI"} }
	old := types.ConversationRecord{ID: "old", Role: types.RoleUser, Source: types.TextInputSource, Text: "湖の写真", CreatedAt: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}
	if err := s.cfg.History.Append(old); err != nil {
		t.Fatal(err)
	}
	if err := s.cfg.History.ArchivePrefix(s.cfg.History.Snapshot()); err != nil {
		t.Fatal(err)
	}
	input := types.ConversationRecord{ID: "req", Role: types.RoleUserPost, Source: types.TextInputSource, Text: "どんな写真？"}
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

func TestRecallModelSizeErrorDoesNotExposeProviderBody(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"context", http.StatusBadRequest, `{"error":{"code":"context_length_exceeded","message":"private archive data"}}`},
		{"request size", http.StatusRequestEntityTooLarge, "private archive data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls == 1 {
					_, _ = w.Write([]byte(`{"id":"first","output":[{"type":"function_call","call_id":"search","name":"search-conversation-history","arguments":"{\"start\":\"2026-12-01\",\"end\":\"2026-12-31\"}"}]}`))
					return
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer api.Close()
			s := testStage(t, &fakeAPI{}, &lightTool{})
			s.cfg.Endpoint, s.cfg.Client = api.URL, api.Client()
			old := types.ConversationRecord{ID: "old", Role: types.RoleUser, Source: types.TextInputSource, Text: "湖の写真", CreatedAt: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)}
			if err := s.cfg.History.Append(old); err != nil {
				t.Fatal(err)
			}
			input := types.ConversationRecord{ID: "req", Role: types.RoleUserPost, Source: types.TextInputSource, Text: "どんな写真？"}
			s.think(context.Background(), types.BrainRequest{Input: &input})
			got := records(s)
			if len(got) != 1 || !strings.Contains(got[0].Record.Error, "扱える量を超えました") ||
				!strings.Contains(got[0].Record.Text, "日時の範囲や画像を絞って") ||
				strings.Contains(got[0].Record.Error, "private archive data") {
				t.Fatal(got)
			}
		})
	}
}
