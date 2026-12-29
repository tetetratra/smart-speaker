package playbackvolume

import (
	"context"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

func TestSetPlaybackVolume(t *testing.T) {
	store := &globalsettings.Store{}
	tool := &Tool{Store: store}
	run := func(args map[string]any) (map[string]any, error) {
		return tool.Run(context.Background(), args)
	}
	if got, err := run(map[string]any{"level": "quiet"}); err != nil || got["previous"] != "low" || got["level"] != "quiet" {
		t.Fatalf("段階を指定して変えられない: %v %v", got, err)
	}
	if got, err := run(map[string]any{"level": "up"}); err != nil || got["previous"] != "quiet" || got["level"] != "low" {
		t.Fatalf("1段階上げられない: %v %v", got, err)
	}
	if got, err := run(map[string]any{"level": "down"}); err != nil || got["level"] != "quiet" || store.Volume() != "quiet" {
		t.Fatalf("1段階下げられない: %v %v", got, err)
	}
	for _, args := range []map[string]any{{}, {"level": "loud"}, {"level": 1}, {"level": "low", "device": "a"}} {
		if _, err := run(args); err == nil {
			t.Fatalf("不正な引数を受け付けた: %v", args)
		}
	}
	if store.Volume() != "quiet" {
		t.Fatal("不正な引数で音量が変わった")
	}
}

func TestGetPlaybackVolume(t *testing.T) {
	store := &globalsettings.Store{}
	tool := &GetTool{Store: store}
	if got, err := tool.Run(context.Background(), nil); err != nil || got["level"] != globalsettings.DefaultVolume {
		t.Fatalf("既定の音量を返さない: %v %v", got, err)
	}
	store.SetVolume("boost")
	if got, err := tool.Run(context.Background(), map[string]any{}); err != nil || got["level"] != "boost" {
		t.Fatalf("今の音量を返さない: %v %v", got, err)
	}
	if _, err := tool.Run(context.Background(), map[string]any{"level": "low"}); err == nil {
		t.Fatal("引数を受け付けた")
	}
}
