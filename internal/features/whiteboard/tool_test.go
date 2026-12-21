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
		s, err := NewStore(path)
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
	description := (&Tool{}).Definition()["description"].(string)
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
