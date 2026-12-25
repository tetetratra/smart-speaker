package brain

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type imageTool struct{ url string }

func (t imageTool) Name() string { return "switchbot_execute_scene" }
func (t imageTool) Run(context.Context, map[string]any) (map[string]any, error) {
	return map[string]any{"url": "https://example.com", tools.ImageResultKey: tools.ImageResult{URL: t.url}}, nil
}
func TestToolImageReachesNextModelInputWithoutBase64History(t *testing.T) {
	var imageBytes bytes.Buffer
	if err := jpeg.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	url := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(imageBytes.Bytes())
	api := &fakeAPI{replies: []string{
		`{"id":"r1","output":[{"type":"function_call","call_id":"image","name":"switchbot_execute_scene","arguments":"{}"}]}`,
		`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":null,\"text\":\"確認した。\",\"reference\":\"\"}"}]}]}`,
	}}
	s := testStage(t, api, imageTool{url: url})
	s.think(t.Context(), types.BrainRequest{RequestID: "image"})
	output := api.payloads[1]["input"].([]any)[0].(map[string]any)["output"].([]any)
	if len(output) != 2 || output[1].(map[string]any)["image_url"] != url {
		t.Fatal(output)
	}
	for _, record := range records(s) {
		if strings.Contains(record.TextRecord().Text, "data:image") {
			t.Fatal("画像データが文章の履歴に入った")
		}
	}
}
