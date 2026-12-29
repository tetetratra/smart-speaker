package tts

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
	types "github.com/tetetratra/smart-speaker/internal/types"
)

type blockingSynthesizer struct {
	started chan struct{}
	release chan struct{}
}

func (s *blockingSynthesizer) Name() string { return "first" }
func (s *blockingSynthesizer) SynthesizeSpeech(ctx context.Context, _ string) (synthesizedSpeech, error) {
	close(s.started)
	select {
	case <-s.release:
		return synthesizedSpeech{PCM: []byte{1, 2}}, nil
	case <-ctx.Done():
		return synthesizedSpeech{}, ctx.Err()
	}
}

func TestSelectorSwitchDuringSpeechPreservesCurrentAndChangesNext(t *testing.T) {
	first := &blockingSynthesizer{started: make(chan struct{}), release: make(chan struct{})}
	next := &fakeSynthesizer{pcm: []byte{3, 4}}
	settings := &globalsettings.Store{}
	settings.SetTTSProvider("first")
	selector := &Selector{settings: settings, options: []ProviderOption{{ID: "first"}, {ID: "next"}}, synthesizers: map[string]speechSynthesizer{"first": first, "next": next}}
	stage, err := NewStage(selector)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go stage.Run(ctx)
	defer stage.Close()
	stage.Upstream <- types.EventTimelineItem{TimelineItem: types.TimelineItem{Kind: types.TimelineKindSpeech, Text: "切り替え前"}}
	select {
	case <-first.started:
	case <-ctx.Done():
		t.Fatal("最初の音声生成が開始されませんでした")
	}
	switched := make(chan error, 1)
	go func() { _, err := selector.Select("next"); switched <- err }()
	select {
	case err := <-switched:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("生成中の音声が切り替えを妨げました")
	}
	close(first.release)
	if got := receiveEvent(t, stage.Downstream).(types.EventPlayableSpeech).PlayableSpeech.Audio; got != base64.StdEncoding.EncodeToString([]byte{1, 2}) {
		t.Fatal("生成中の音声が変更されました")
	}
	stage.Upstream <- types.EventTimelineItem{TimelineItem: types.TimelineItem{Kind: types.TimelineKindSpeech, Text: "切り替え後"}}
	if got := receiveEvent(t, stage.Downstream).(types.EventPlayableSpeech).PlayableSpeech.Audio; got != base64.StdEncoding.EncodeToString(next.pcm) {
		t.Fatal("次の音声に選択が反映されていません")
	}
}

func TestNewSelectorBuildsOptionsFromProviders(t *testing.T) {
	s, err := newTestSelector(Config{Providers: []ProviderConfig{
		{ID: "zundamon", Label: "VOICEVOX（ずんだもん）", URL: "http://tts-voicevox:8080/tts?speaker=1", Credit: " VOICEVOX:ずんだもん "},
		{ID: "eleven", URL: "https://tts.example.test/tts"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got := s.Snapshot()
	want := Selection{Provider: "zundamon", Providers: []ProviderOption{
		{ID: "zundamon", Label: "VOICEVOX（ずんだもん）", Credit: "VOICEVOX:ずんだもん"},
		{ID: "eleven", Label: "eleven"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Snapshot() = %+v, want %+v", got, want)
	}
}

// 選んだ音声合成はファイルに保存され、作り直した Selector に引き継がれる。一覧から消えていれば先頭に戻る。
func TestSelectorPersistsSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "tts.json")
	cfg := Config{StorePath: path, Providers: []ProviderConfig{{ID: "a", URL: "http://a.test/tts"}, {ID: "b", URL: "http://b.test/tts"}}}
	s, err := newTestSelector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if s.Snapshot().Provider != "a" {
		t.Fatalf("保存がないときの選択 = %q, want a", s.Snapshot().Provider)
	}
	if _, err := s.Select("b"); err != nil {
		t.Fatal(err)
	}
	if s, err = newTestSelector(cfg); err != nil || s.Snapshot().Provider != "b" {
		t.Fatalf("再起動後に選択が引き継がれない: %v %v", s, err)
	}

	cfg.Providers = cfg.Providers[:1]
	if s, err = newTestSelector(cfg); err != nil || s.Snapshot().Provider != "a" {
		t.Fatalf("一覧にない選択から先頭に戻らない: %v %v", s, err)
	}
}

func TestNewSelectorRejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{name: "no providers", cfg: Config{}},
		{name: "empty id", cfg: Config{Providers: []ProviderConfig{{URL: "http://a.test/tts"}}}},
		{name: "duplicated id", cfg: Config{Providers: []ProviderConfig{{ID: "a", URL: "http://a.test/tts"}, {ID: "a", URL: "http://b.test/tts"}}}},
		{name: "relative url", cfg: Config{Providers: []ProviderConfig{{ID: "a", URL: "/tts"}}}},
		{name: "non http url", cfg: Config{Providers: []ProviderConfig{{ID: "a", URL: "ftp://a.test/tts"}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := newTestSelector(tt.cfg); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestSelectorRejectsUnknownProviderWithoutChangingSelection(t *testing.T) {
	s, err := newTestSelector(Config{Providers: []ProviderConfig{{ID: "a", URL: "http://a.test/tts"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"unknown", ""} {
		if _, err := s.Select(provider); err == nil {
			t.Fatalf("%qが受理されました", provider)
		}
		if s.Snapshot().Provider != "a" {
			t.Fatal("エラー時に選択が変わりました")
		}
	}
}
