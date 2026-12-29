package whiteboard

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestBoardsRestoreFromRecordedSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	history, err := conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	board, widget := NewView(history, WhiteboardTarget), NewView(history, WidgetTarget)
	bt, wt := &Tool{Target: WhiteboardTarget}, &Tool{Target: WidgetTarget}
	executor := execution.New(map[string]tools.Handler{bt.Name(): bt, wt.Name(): wt})
	ctx := execution.WithObserver(t.Context(), func(c context.Context, req types.ToolRequest, result types.ToolResultRecord) error {
		return execution.Record(c, req, result, req.Name, true, func(_ context.Context, r types.ConversationInput) error { return history.Append(r) })
	})
	run := func(name, raw string) string {
		r := executor.Execute(ctx, types.ToolRequest{Name: name, Arguments: json.RawMessage(raw)})
		return types.OutputError(string(r.Output))
	}
	snapshot := func(v *View) string { return string(v.ScreenSetting().Snapshot()["blocks"].(json.RawMessage)) }
	updates, cancel := board.ScreenSetting().Subscribe()
	defer cancel()
	if got := snapshot(board); got != "[]" {
		t.Fatal(got)
	}
	if err := run(bt.Name(), `{"content":"最初のボード"}`); err != "" {
		t.Fatal(err)
	}
	select {
	case <-updates:
	default:
		t.Fatal("通知がない")
	}
	if err := run(wt.Name(), `{"blocks":[{"type":"html","html":"<p>朝の予定</p>"}]}`); err != "" {
		t.Fatal(err)
	}
	if !strings.Contains(snapshot(board), "最初のボード") || !strings.Contains(snapshot(widget), "朝の予定") {
		t.Fatal(snapshot(board), snapshot(widget))
	}
	select {
	case <-updates:
		t.Fatal("別の表示先の通知")
	default:
	}
	if err := run(bt.Name(), `{"blocks":[{"type":"table","rows":[[{"type":"raw_text","text":"10:00"}]]},{"type":"image","image_url":"https://example.invalid/sample.png","alt_text":"予定"}]}`); err != "" {
		t.Fatal(err)
	}
	<-updates
	want := snapshot(board)
	if !strings.Contains(want, "10:00") || strings.Contains(want, "最初のボード") {
		t.Fatal(want)
	}
	for _, invalid := range []string{`{"blocks":[{"type":"actions"}]}`, `{"blocks":[{"type":"table","rows":[[]]}]}`, `{"blocks":[{"type":"image","image_url":"/settings","alt_text":"説明"}]}`, `{"content":"前","blocks":[]}`, `{"blocks":[{"type":"html","html":""}]}`} {
		if run(bt.Name(), invalid) == "" || snapshot(board) != want {
			t.Fatal(invalid, snapshot(board))
		}
		select {
		case <-updates:
			t.Fatal("失敗時に更新通知")
		default:
		}
	}
	if err := history.ArchivePrefix(history.Snapshot()); err != nil {
		t.Fatal(err)
	}
	reopened, err := conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot(NewView(reopened, WhiteboardTarget)) != want || !strings.Contains(snapshot(NewView(reopened, WidgetTarget)), "朝の予定") {
		t.Fatal("退避済みの原本から復元できない")
	}
	if run(bt.Name(), `{"blocks":[]}`) != "" || snapshot(board) != "[]" {
		t.Fatal(snapshot(board))
	}
	reopened, err = conversationhistory.NewStore(path)
	if err != nil || snapshot(NewView(reopened, WhiteboardTarget)) != "[]" {
		t.Fatal(err)
	}
}

func TestDefinitionExampleUsesSupportedBlocks(t *testing.T) {
	description := (&Tool{Target: WhiteboardTarget}).Definition()["description"].(string)
	_, example, ok := strings.Cut(description, "JSON例: ")
	if !ok {
		t.Fatal("ツールの説明に JSON 例がありません")
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(example), &args); err != nil {
		t.Fatal(err)
	}
	blocks, err := boardBlocks(args)
	if err != nil || len(blocks) != 3 || blocks[0].Type != "markdown" || blocks[1].Type != "table" || blocks[2].Type != "image" {
		t.Fatal(blocks, err)
	}
}

func TestWidgetUsesSameBlockDefinitionAndValidation(t *testing.T) {
	bt, wt := &Tool{Target: WhiteboardTarget}, &Tool{Target: WidgetTarget}
	bp, _ := json.Marshal(bt.Definition()["parameters"])
	wp, _ := json.Marshal(wt.Definition()["parameters"])
	if string(bp) != string(wp) {
		t.Fatal("引数の定義が異なります")
	}
	for _, tool := range []*Tool{bt, wt} {
		for _, path := range []string{"/api/conversation/images/00000000-0000-4000-8000-000000000001", "https://example.invalid/image.png"} {
			if _, err := tool.Run(t.Context(), map[string]any{"blocks": []any{map[string]any{"type": "image", "image_url": path, "alt_text": "添付画像"}}}); err != nil {
				t.Fatal(path, err)
			}
		}
		for _, path := range []string{"/settings", "//evil.invalid/api/conversation/images/00000000-0000-4000-8000-000000000001", "/api/conversation/images/00000000-0000-4000-8000-000000000001?x=1", "/api/conversation/images/00000000-0000-4000-8000-000000000001/../foo", "/api/conversation/images/00000000-0000-4000-8000-000000000001#x", "/api/conversation/images/00000000-0000-4000-8000-000000000001\n", "/api/conversation/images/not-a-uuid"} {
			if _, err := tool.Run(t.Context(), map[string]any{"blocks": []any{map[string]any{"type": "image", "image_url": path, "alt_text": "添付画像"}}}); err == nil {
				t.Fatal("許可しないパス", path)
			}
		}
	}
}
