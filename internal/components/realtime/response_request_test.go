package realtime

import (
	"context"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestShouldRotate(t *testing.T) {
	now := time.Now()
	s := &stage{cfg: Config{RotateAfter: 55 * time.Minute, Pause: playbackpause.NewStore()}}
	for _, c := range []struct {
		age, quiet time.Duration
		want       bool
	}{
		{20 * time.Minute, 10 * time.Minute, false},
		{35 * time.Minute, 2 * time.Minute, false},
		{35 * time.Minute, 6 * time.Minute, true},
		{56 * time.Minute, 0, true},
	} {
		s.started, s.lastTalk = now.Add(-c.age), now.Add(-c.quiet)
		if got := s.shouldRotate(now); got != c.want {
			t.Fatal(c, got)
		}
	}
}

// セッションを張ったら、新しいセッションで会話AIの文脈が変わることが分かるよう、目印の記録を画面に出さずに残す。
func TestSessionStartIsRecorded(t *testing.T) {
	r := newRig(t)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		for _, record := range r.history.Snapshot() {
			if record.Source == types.SessionStartSource {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("セッション開始の目印がありません", r.history.Snapshot())
}

// 話し始めでは、相槌かもしれないので世代を進めず、読み上げを止めるだけにする。
func TestSpeechStartPausesWithoutAdvancingGeneration(t *testing.T) {
	s := newTestStage(t)
	before := s.cfg.Generation.Current()
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_started", "item_id": "user1"})
	if e := <-s.input.Downstream; !types.Is[types.EventSpeechStart](e) {
		t.Fatal(e)
	}
	if s.cfg.Generation.Current() != before || s.voice.generation != before {
		t.Fatal("話し始めで世代を進めました", s.cfg.Generation.Current())
	}
	if !paused(s.cfg.Pause) {
		t.Fatal("話し始めで読み上げを止めていません")
	}
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_stopped", "item_id": "user1"})
	if e := <-s.input.Downstream; !types.Is[types.EventSpeechEnd](e) {
		t.Fatal(e)
	}
	if !paused(s.cfg.Pause) {
		t.Fatal("判定を待たずに読み上げを再開しました")
	}
}

// 会話の流れが割り込みと判定して世代を進めたら、読み上げきれなかった応答が遮られたことを記録する。
func TestInterruptionIsRecordedWhenFlowAdvancesGeneration(t *testing.T) {
	s := newTestStage(t)
	gen := s.cfg.Generation.Current()
	s.items["a1"] = &assistantItem{generation: gen, generated: "明日は晴れで、夕方から雨です。", sent: "明日は晴れで、"}
	s.itemOrder = []string{"a1"}
	s.pendingOutput["a1"] = true
	s.handle(context.Background(), types.EventGenerationChanged{GenerationChanged: types.GenerationChanged{GenerationID: s.cfg.Generation.Next()}})
	record := (<-s.response.Downstream).(types.EventConversationInput).ConversationInput
	if record.TextRecord().Text != interruptedText || record.TextRecord().GenerationID != gen {
		t.Fatal(record)
	}
}

// paused は、一時停止の hook を付けたステージで、音声フレームを受け取れずに待たされるかを確かめる。
func paused(pause *playbackpause.Store) bool {
	st := &graph.Stage{Upstream: make(chan types.Event, 1)}
	playbackpause.AttachHold(st, pause)
	st.Upstream <- types.EventAudioFrame{}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, ok := st.Receive(ctx)
	return !ok
}
