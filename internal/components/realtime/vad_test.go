package realtime

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/vadgate"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestLocalVADInitFailureStopsRealtimeStartup(t *testing.T) {
	cause := errors.New("テスト用の読込失敗")
	cfg := Config{APIKey: "local-test", Generation: generation.NewStore(), Pause: playbackpause.NewStore()}
	stages, err := newStages(cfg, func() (audioGate, error) { return nil, cause })
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "ローカルVADの初期化") || stages.Session != nil {
		t.Fatalf("初期化に失敗したら、音声を転送するステージを作らずエラーを返す: %#v, %v", stages, err)
	}
}

func TestLocalVADWaitsInNormalModeAndBypassesInHalfAwake(t *testing.T) {
	store, err := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, func(c *Config) { c.WakeMode = store })
	frame := types.EventRTCPeerAudioFrame{RTCPeerAudioFrame: types.RTCPeerAudioFrame{PeerID: "test", PCM: make([]byte, 1920), SampleRate: 48000, Channels: 1}}
	noAudio := func() {
		t.Helper()
		deadline := time.After(60 * time.Millisecond)
		for {
			select {
			case cmd := <-r.commands:
				if cmd["type"] == "input_audio_buffer.append" {
					t.Fatal("待機中に音声が送られました")
				}
			case <-deadline:
				return
			}
		}
	}
	for i := 0; i < 12; i++ {
		r.node.Upstream <- frame
	}
	noAudio()
	if _, err := store.SetRequired(true); err != nil {
		t.Fatal(err)
	}
	select {
	case r.conn = <-r.connections:
	case <-r.ctx.Done():
		t.Fatal(r.ctx.Err())
	}
	r.wait("session.update")
	r.send(map[string]any{"type": "session.updated"})
	r.node.Upstream <- frame
	noAudio()
	store.Wake()
	// 発話と見なせない無音も、従来の半覚醒では入力としてそのまま届く。
	r.node.Upstream <- frame
	r.wait("input_audio_buffer.append")
	store.Doze()
	r.node.Upstream <- frame
	r.wait("input_audio_buffer.clear")
	noAudio()
}

func TestVADWaitingIsTargetedAndResetOnSelectionChange(t *testing.T) {
	ctx := context.Background()
	s := newTestStage(t)
	s.vad, _ = vadgate.New()
	s.cfg.Display = display.NewStore()
	s.cfg.Display.Join("a", "端末A")
	s.cfg.Display.Join("b", "端末B")
	s.ready = true
	s.peers = map[string]bool{"a": true, "b": true}
	if err := s.cfg.Display.Select("端末A"); err != nil {
		t.Fatal(err)
	}
	s.selectInput(ctx)
	want := func(peer string, waiting bool) {
		t.Helper()
		select {
		case e := <-s.session.Downstream:
			if e != (types.EventVADWaiting{PeerID: peer, Waiting: waiting}) {
				t.Fatalf("待機状態の通知: %#v", e)
			}
		default:
			t.Fatal("待機状態が通知されませんでした")
		}
	}
	want("a", true)
	if err := s.cfg.Display.Select("端末B"); err != nil {
		t.Fatal(err)
	}
	s.selectInput(ctx)
	want("a", false)
	want("b", true)
	s.ready = false
	s.publishVADWaiting(ctx)
	want("b", false)
}

func TestVADRejectsOldProviderSpeechBeforeNextPeerAudio(t *testing.T) {
	for _, roundTrip := range []bool{false, true} {
		name := "AからB"
		if roundTrip {
			name = "AからBを経由してA"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s := newTestStage(t)
			s.vad, _ = vadgate.New()
			s.cfg.Display = display.NewStore()
			s.cfg.Display.Join("a", "端末A")
			s.cfg.Display.Join("b", "端末B")
			if err := s.cfg.Display.Select("端末A"); err != nil {
				t.Fatal(err)
			}
			s.selectInput(ctx)
			if err := s.cfg.Display.Select("端末B"); err != nil {
				t.Fatal(err)
			}
			if roundTrip {
				if err := s.cfg.Display.Select("端末A"); err != nil {
					t.Fatal(err)
				}
			}
			// 選択された側の音声フレームもタイマーもまだ届いていない。
			s.serverEvent(ctx, []byte(`{"type":"input_audio_buffer.speech_started","item_id":"old"}`))
			popCommand(t, s, "input_audio_buffer.clear")
			s.serverEvent(ctx, []byte(`{"type":"input_audio_buffer.committed","item_id":"old"}`))
			popCommand(t, s, "conversation.item.delete")
			if s.speaking || s.voice != nil || s.awaitingInputCommit != "" {
				t.Fatal("旧端末の発話を新しい端末の発話として開始しました")
			}
			s.serverEvent(ctx, []byte(`{"type":"input_audio_buffer.cleared"}`))
			s.serverEvent(ctx, []byte(`{"type":"input_audio_buffer.speech_started","item_id":"new"}`))
			if !s.speaking || s.voice.latest().itemID != "new" {
				t.Fatal("確認後の新しい発話を受け取れませんでした")
			}
		})
	}
}
