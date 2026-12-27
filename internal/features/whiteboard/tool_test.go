package whiteboard

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestWhiteboardReplacesThenReopensWithoutConversationHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "whiteboard.json")
	open := func() *Store {
		t.Helper()
		s, err := NewStore(path, WhiteboardTarget)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	store := open()
	tool := &Tool{Store: store}
	run := func(raw string) error {
		var args map[string]any
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			t.Fatal(err)
		}
		_, err := tool.Run(t.Context(), args)
		return err
	}
	snapshot := func(s *Store) string { return string(s.ScreenSetting().Snapshot()["blocks"].(json.RawMessage)) }
	if err := run(`{"content":"最初のボード"}`); err != nil {
		t.Fatal(err)
	}
	if got := snapshot(open()); !strings.Contains(got, "最初のボード") {
		t.Fatal(got)
	}
	if err := run(`{"blocks":[{"type":"markdown","text":"明日の予定"},{"type":"table","rows":[[{"type":"raw_text","text":"時刻"}],[{"type":"raw_text","text":"10:00"}]]},{"type":"image","image_url":"https://example.invalid/sample.png","alt_text":"予定のイメージ"}]}`); err != nil {
		t.Fatal(err)
	}
	second := snapshot(open())
	if strings.Contains(second, "最初のボード") || !strings.Contains(second, "10:00") || !strings.Contains(second, "image_url") {
		t.Fatal(second)
	}
	for _, invalid := range []string{`{"blocks":[{"type":"actions"}]}`, `{"blocks":[{"type":"table","rows":[[]]}]}`, `{"blocks":[{"type":"image","image_url":"/settings","alt_text":"説明"}]}`, `{"content":"前","blocks":[]}`} {
		if err := run(invalid); err == nil || snapshot(store) != second {
			t.Fatal(invalid, err)
		}
	}
	if err := run(`{"blocks":[]}`); err != nil || snapshot(open()) != "[]" {
		t.Fatal(err, snapshot(open()))
	}
}

func TestDefinitionExampleUsesSupportedBlocks(t *testing.T) {
	store, err := NewStore("", WhiteboardTarget)
	if err != nil {
		t.Fatal(err)
	}
	description := (&Tool{Store: store}).Definition()["description"].(string)
	_, example, ok := strings.Cut(description, "JSON例: ")
	if !ok {
		t.Fatal("ツールの説明に JSON 例がありません")
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(example), &args); err != nil {
		t.Fatal(err)
	}
	blocks, err := boardBlocks(args)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 3 || blocks[0].Type != "markdown" || blocks[1].Type != "table" || blocks[2].Type != "image" {
		t.Fatal("JSON 例には対応する3種類のブロックが必要です")
	}
}

// HTMLは従来のブロックと同じ配信・保存形式で保持される。
func TestHTMLBoardKeepsOriginalAndReplacesExistingBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "whiteboard.json")
	store, err := NewStore(path, WhiteboardTarget)
	if err != nil {
		t.Fatal(err)
	}
	tool := &Tool{Store: store}
	html := `<style>.card{color:teal}</style><svg viewBox="0 0 10 10"><circle cx="5" cy="5" r="4"/></svg><p class="card">図</p>`
	input := map[string]any{"blocks": []any{map[string]any{"type": "markdown", "text": "見出し"}, map[string]any{"type": "html", "html": html}}}
	if _, err := tool.Run(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewStore(path, WhiteboardTarget)
	if err != nil {
		t.Fatal(err)
	}
	var got []block
	if err := json.Unmarshal(reopened.ScreenSetting().Snapshot()["blocks"].(json.RawMessage), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Type != "html" || got[1].HTML == nil || *got[1].HTML != html {
		t.Fatal("保存したHTMLを元のまま復元できません", got)
	}
	want := string(store.ScreenSetting().Snapshot()["blocks"].(json.RawMessage))
	for _, invalid := range []string{`{"blocks":[{"type":"html"}]}`, `{"blocks":[{"type":"html","html":""}]}`, `{"blocks":[{"type":"html","html":12}]}`} {
		var args map[string]any
		if err := json.Unmarshal([]byte(invalid), &args); err != nil {
			t.Fatal(err)
		}
		if _, err := tool.Run(t.Context(), args); err == nil || string(store.ScreenSetting().Snapshot()["blocks"].(json.RawMessage)) != want {
			t.Fatal("無効な入力でボードを更新しました", invalid, err)
		}
	}
	if _, err := tool.Run(t.Context(), map[string]any{"content": "既存アクションの表示"}); err != nil {
		t.Fatal(err)
	}
	if got := string(store.ScreenSetting().Snapshot()["blocks"].(json.RawMessage)); strings.Contains(got, "html") || !strings.Contains(got, "既存アクションの表示") {
		t.Fatal(got)
	}
}

func TestWidgetUsesSameBlockDefinitionAndValidation(t *testing.T) {
	board, _ := NewStore("", WhiteboardTarget)
	widget, _ := NewStore("", WidgetTarget)
	boardTool, widgetTool := &Tool{Store: board}, &Tool{Store: widget}
	if widgetTool.Name() != "set_widget" || boardTool.Name() != "set_whiteboard" || widget.ScreenSetting().StateType != "widget" {
		t.Fatal(widgetTool.Name(), boardTool.Name(), widget.ScreenSetting().StateType)
	}
	boardParams, _ := json.Marshal(boardTool.Definition()["parameters"])
	widgetParams, _ := json.Marshal(widgetTool.Definition()["parameters"])
	if string(boardParams) != string(widgetParams) {
		t.Fatal("引数の定義が異なります")
	}
	for _, tool := range []*Tool{boardTool, widgetTool} {
		if _, err := tool.Run(t.Context(), map[string]any{"blocks": []any{map[string]any{"type": "html", "html": `<p>$x^2$</p>`}}}); err != nil {
			t.Fatal(err)
		}
		if _, err := tool.Run(t.Context(), map[string]any{"blocks": []any{map[string]any{"type": "html", "html": ""}}}); err == nil {
			t.Fatal("空HTMLが受理されました")
		}
		got := string(tool.Store.ScreenSetting().Snapshot()["blocks"].(json.RawMessage))
		if !strings.Contains(got, "$x^2$") {
			t.Fatal(got)
		}
	}
}

func TestConversationImagePathInBothBoards(t *testing.T) {
	const image = "/api/conversation/images/00000000-0000-4000-8000-000000000001"
	for _, target := range []Target{WhiteboardTarget, WidgetTarget} {
		store, err := NewStore("", target)
		if err != nil {
			t.Fatal(err)
		}
		tool := &Tool{Store: store}
		for _, path := range []string{image, "https://example.invalid/image.png"} {
			if _, err := tool.Run(t.Context(), map[string]any{"blocks": []any{map[string]any{"type": "image", "image_url": path, "alt_text": "添付画像"}}}); err != nil {
				t.Fatal(path, err)
			}
			if got := string(store.ScreenSetting().Snapshot()["blocks"].(json.RawMessage)); !strings.Contains(got, path) {
				t.Fatal(got)
			}
		}
		for _, path := range []string{"/settings", "//evil.invalid" + image, image + "?x=1", image + "/../foo", image + "#x", image + "\n", "/api/conversation/images/not-a-uuid"} {
			if _, err := tool.Run(t.Context(), map[string]any{"blocks": []any{map[string]any{"type": "image", "image_url": path, "alt_text": "添付画像"}}}); err == nil {
				t.Fatal("許可しないパス", path)
			}
		}
	}
}
