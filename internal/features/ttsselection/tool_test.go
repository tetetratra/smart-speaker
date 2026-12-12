package ttsselection

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/components/tts"
)

func TestToolsShareAndPersistSelection(t *testing.T) {
	cfg := tts.Config{StorePath: filepath.Join(t.TempDir(), "tts.json"), Providers: []tts.ProviderConfig{
		{ID: "voicevox", Label: "VOICEVOX", URL: "http://voicevox.test/tts"},
		{ID: "elevenlabs", Label: "ElevenLabs", URL: "http://elevenlabs.test/tts"},
	}}
	selector, err := tts.NewSelector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	get := &Tool{Selector: selector, ReadOnly: true}
	set := &Tool{Selector: selector}
	ctx := context.Background()
	for _, provider := range []string{"voicevox", "elevenlabs", "voicevox"} {
		got, err := set.Run(ctx, map[string]any{"provider": provider})
		if err != nil {
			t.Fatal(err)
		}
		want := selector.Snapshot()
		if got["provider"] != provider || !reflect.DeepEqual(got["providers"], want.Providers) {
			t.Fatalf("切り替え結果 = %#v", got)
		}
		read, err := get.Run(ctx, nil)
		if err != nil || !reflect.DeepEqual(read, got) {
			t.Fatalf("取得結果 = %#v, err = %v", read, err)
		}
		restored, err := tts.NewSelector(cfg)
		if err != nil || restored.Snapshot().Provider != provider {
			t.Fatalf("選択が保存されていません: %v", err)
		}
	}
}

func TestToolsRejectInvalidArgumentsWithoutChangingSelection(t *testing.T) {
	selector, err := tts.NewSelector(tts.Config{Providers: []tts.ProviderConfig{{ID: "voicevox", URL: "http://voicevox.test/tts"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name     string
		readOnly bool
		args     map[string]any
	}{
		{name: "取得時の引数", readOnly: true, args: map[string]any{"provider": "voicevox"}},
		{name: "未指定"},
		{name: "null", args: map[string]any{"provider": nil}},
		{name: "数値", args: map[string]any{"provider": 1}},
		{name: "空文字", args: map[string]any{"provider": ""}},
		{name: "未知のID", args: map[string]any{"provider": "unknown"}},
		{name: "話者指定", args: map[string]any{"provider": "voicevox", "speaker": 3}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := selector.Snapshot()
			tool := &Tool{Selector: selector, ReadOnly: tt.readOnly}
			if _, err := tool.Run(context.Background(), tt.args); err == nil {
				t.Fatal("不正な引数を受け付けました")
			}
			if !reflect.DeepEqual(selector.Snapshot(), before) {
				t.Fatal("エラー時に選択が変わりました")
			}
		})
	}
}
