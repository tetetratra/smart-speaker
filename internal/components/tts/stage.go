package tts

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/graph"
	types "github.com/tetetratra/smart-speaker/internal/types"
)

type streamTTS struct {
	synthesizer func() speechSynthesizer
	node        *graph.Stage
}

func newStageWithSynthesizer(synthesizer speechSynthesizer) (*graph.Stage, error) {
	if synthesizer == nil {
		return nil, fmt.Errorf("tts: synthesizer is required")
	}
	return newStageWithSource(func() speechSynthesizer { return synthesizer }), nil
}

func newStageWithSource(source func() speechSynthesizer) *graph.Stage {
	t := &streamTTS{
		synthesizer: source,
	}
	t.node = &graph.Stage{
		Input:  eventqueue.New[types.Event](),
		Output: eventqueue.New[types.Event](),
		Run:    t.run,
	}
	return t.node
}

func (t *streamTTS) run(ctx context.Context) {
	for {
		evt, ok := t.node.Receive(ctx)
		if !ok {
			return
		}
		if _, ok := evt.(types.EventAgentTimelineEnd); ok {
			t.emit(ctx, evt)
			continue
		}
		event, ok := evt.(types.EventTimelineItem)
		if !ok {
			continue
		}
		item := event.TimelineItem
		if item.Kind != types.TimelineKindSpeech {
			t.emit(ctx, evt)
			continue
		}
		if strings.TrimSpace(item.Text) == "" {
			continue
		}
		t.handleSpeech(ctx, item)
	}
}

func (t *streamTTS) emit(ctx context.Context, evt types.Event) {
	t.node.Send(ctx, evt)
}

func (t *streamTTS) handleSpeech(ctx context.Context, item types.TimelineItem) {
	// 生成開始時の選択を保持し、実行中の合成は切り替えで中断しない。
	synthesizer := t.synthesizer()
	speech, err := synthesizer.SynthesizeSpeech(ctx, item.Text)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("%s: synthesize error: %v", synthesizer.Name(), err)
		}
		return
	}
	duration := ttsDurationSeconds(int64(len(speech.PCM)))
	log.Printf("%s: tts duration=%.3fs bytes=%d", synthesizer.Name(), duration, len(speech.PCM))
	playable := types.PlayableSpeech{
		GenerationID:     item.GenerationID,
		SequenceID:       item.SequenceID,
		Text:             item.Text,
		Audio:            base64.StdEncoding.EncodeToString(speech.PCM),
		DurationSeconds:  duration,
		OriginalTimeline: item,
	}

	t.node.Send(ctx, types.EventPlayableSpeech{PlayableSpeech: playable})
}
