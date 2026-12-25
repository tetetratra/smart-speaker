package execution

import (
	"context"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
	"strings"
	"testing"
)

func TestInvalidTypedImageIsAnErrorButOrdinaryImageFieldIsUnchanged(t *testing.T) {
	for _, value := range []any{tools.ImageResult{URL: "https://example.com/image.jpg"}, "普通のimageキー"} {
		tool := &testTool{run: func(context.Context, map[string]any) (map[string]any, error) {
			return map[string]any{"image": value}, nil
		}}
		record := New(map[string]tools.Handler{"test": tool}).Execute(t.Context(), types.ToolRequest{Name: "test"})
		if len(record.ImageURLs) != 0 {
			t.Fatal("不正な画像を添付した")
		}
		if _, typed := value.(tools.ImageResult); typed {
			if !strings.Contains(string(record.Output), "error") {
				t.Fatal(record)
			}
		} else if strings.Contains(string(record.Output), "error") {
			t.Fatal(record)
		}
	}
}
