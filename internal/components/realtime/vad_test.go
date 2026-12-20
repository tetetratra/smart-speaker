package realtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/vadgate"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestLocalVADWaitsInNormalModeAndBypassesInHalfAwake(t *testing.T) {
	store, err := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	r := newRig(t, func(c *Config) { c.WakeMode = store; c.LocalVAD = true })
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
