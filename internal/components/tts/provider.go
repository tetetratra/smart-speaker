package tts

import (
	"context"
	"fmt"

	"github.com/tetetratra/smart-speaker/internal/graph"
)

const (
	ttsPCMOutputSampleRate     = 24000
	ttsPCMOutputBytesPerSample = 2
	ttsPCMOutputChannels       = 1
	ttsPlaybackPaddingSec      = 0.5
)

// Config は音声合成の設定。音声合成はすべて、URL を叩いて WAV を受け取る外部のアダプタに任せる。
type Config struct {
	Providers []ProviderConfig
	// StorePath はグローバル設定が画面で選んだ音声合成を保存するファイル。空なら保存せず、毎回先頭から始める。
	StorePath string
}

// ProviderConfig は1つの音声合成の設定。
// URL へ JSON {"text": "..."} を POST し、24kHz・16bit・モノラルの WAV を受け取る。
// 話者などの指定は URL のクエリに書き、コアは解釈しない。
type ProviderConfig struct {
	ID    string
	Label string
	URL   string
	// Credit は、その音声合成を使うときに画面へ表示するクレジット表記。不要なら空。
	Credit string
}

type synthesizedSpeech struct {
	PCM []byte
}

type speechSynthesizer interface {
	Name() string
	SynthesizeSpeech(ctx context.Context, text string) (synthesizedSpeech, error)
}

// NewStage は、音声生成のたびに selector で選ばれている音声合成を使うステージを作る。
func NewStage(selector *Selector) (*graph.Stage, error) {
	if selector == nil {
		return nil, fmt.Errorf("tts: selector is required")
	}
	return newStageWithSource(selector.current), nil
}

func ttsDurationSeconds(bytes int64) float64 {
	if bytes <= 0 {
		return 0
	}
	denom := float64(ttsPCMOutputSampleRate * ttsPCMOutputBytesPerSample * ttsPCMOutputChannels)
	return float64(bytes)/denom + ttsPlaybackPaddingSec
}
