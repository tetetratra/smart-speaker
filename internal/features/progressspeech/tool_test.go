package progressspeech

import (
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/tools/execution"
)

func TestProgressTool(t *testing.T) {
	var spoken []string
	ctx := execution.WithInterimReply(t.Context(), func(text string) error {
		spoken = append(spoken, text)
		return nil
	})
	tool := Tool{}
	for _, args := range []map[string]any{{}, {"text": 123}, {"text": "  "}, {"text": strings.Repeat("あ", 81)}, {"text": "確認中", "other": true}} {
		if _, err := tool.Run(ctx, args); err == nil {
			t.Fatal(args)
		}
	}
	if _, err := tool.Run(t.Context(), map[string]any{"text": "確認中"}); err == nil {
		t.Fatal("会話外で実行された")
	}
	if result, err := tool.Run(ctx, map[string]any{"text": " 確認中だよ。 "}); err != nil || result["accepted"] != true || len(spoken) != 1 || spoken[0] != "確認中だよ。" {
		t.Fatal(result, err, spoken)
	}
}
