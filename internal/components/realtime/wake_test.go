package realtime

import (
	"context"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/types"
	"path/filepath"
	"testing"
	"time"
)

func TestDozingIgnoresSpeechWithoutRecording(t *testing.T) {
	store, _ := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
	store.SetRequired(true, time.Now())
	r := newRig(t, func(c *Config) { c.WakeMode = store })
	for _, kind := range []string{"input_audio_buffer.speech_started", "input_audio_buffer.speech_stopped", "input_audio_buffer.committed"} {
		r.send(map[string]any{"type": kind, "item_id": "meeting"})
	}
	r.wait("conversation.item.delete")
	if len(r.records()) != 0 || !store.Snapshot(time.Now()).Gated() {
		t.Fatal("まどろみ中の音声に反応しました")
	}
}

// 頭脳AIのツールでまどろみモードが解除されたら、接続を作り直して、通常の発話にも応答できるようにする。
func TestRequiredModeChangedOutsideIsAppliedToSession(t *testing.T) {
	store, err := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SetRequired(true, time.Now()); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, func(c *Config) { c.WakeMode = store })
	if _, err = store.SetRequired(false, time.Now()); err != nil {
		t.Fatal(err)
	}
	select {
	case r.conn = <-r.connections:
	case <-r.ctx.Done():
		t.Fatal(r.ctx.Err())
	}
	update := r.wait("session.update")
	input := update["session"].(map[string]any)["audio"].(map[string]any)["input"].(map[string]any)
	if input["turn_detection"].(map[string]any)["interrupt_response"] != true {
		t.Fatal("モード解除が反映されませんでした")
	}
	r.send(map[string]any{"type": "session.updated"})
	// 解除後は通常の発話で応答を開始できる。
	r.utterance("ordinary")
	r.wait("response.create")
}

// 半覚醒中は、接続を作り直さずに音声とクラウドの発話検出を使い、終了時に未確定の音声を捨てる。
func TestConversationAfterWakeUsesAudioUntilItEnds(t *testing.T) {
	s, _ := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
	s.SetRequired(true, time.Now())
	r := newRig(t, func(c *Config) { c.WakeMode = s })
	frame := types.EventRTCPeerAudioFrame{RTCPeerAudioFrame: types.RTCPeerAudioFrame{PeerID: "test", PCM: make([]byte, 1920), SampleRate: 48000, Channels: 1}}
	r.node.Upstream <- frame
	s.Wake(time.Now())
	r.node.Upstream <- frame
	r.wait("input_audio_buffer.append")
	before := s.Snapshot(time.Now()).AwakeUntil
	time.Sleep(10 * time.Millisecond)
	r.utterance("followup")
	r.wait("response.create")
	if after := s.Snapshot(time.Now()).AwakeUntil; after == nil || !after.After(*before) {
		t.Fatal("会話中の発話で時間を数え直していません", before, after)
	}
	// 会話中が終わると接続は維持したまま、未確定の音声を捨てて音声を送らなくなる。
	if _, err := s.SetRequired(true, time.Now()); err != nil {
		t.Fatal(err)
	}
	r.node.Upstream <- frame
	r.wait("input_audio_buffer.clear")
	timer := time.NewTimer(80 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case c := <-r.commands:
			if c["type"] == "input_audio_buffer.append" || c["type"] == "session.update" {
				t.Fatal("会話の終了後に音声を送るか接続を作り直しました", c)
			}
		case conn := <-r.connections:
			t.Fatal("会話中の切替で再接続しました", conn)
		case <-timer.C:
			return
		}
	}
}

// 期限切れ後はクラウドに音声を送らず、残った音声も捨てる。
func TestAwakeExpiryStopsAudio(t *testing.T) {
	settings := wakemode.DefaultSettings()
	settings.ConversationTimeout = 500 * time.Millisecond
	store, err := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), settings)
	if err != nil {
		t.Fatal(err)
	}
	store.SetRequired(true, time.Now())
	r := newRig(t, func(c *Config) { c.WakeMode = store })
	deadline := *store.Wake(time.Now()).AwakeUntil
	frame := types.EventRTCPeerAudioFrame{RTCPeerAudioFrame: types.RTCPeerAudioFrame{PeerID: "test", PCM: make([]byte, 1920), SampleRate: 48000, Channels: 1}}
	r.node.Upstream <- frame
	r.wait("input_audio_buffer.append")
	time.Sleep(time.Until(deadline) + 10*time.Millisecond)
	r.node.Upstream <- frame
	r.wait("input_audio_buffer.clear")
	r.send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "expired"})
	r.wait("conversation.item.delete")
	if len(r.records()) != 0 {
		t.Fatal("まどろみ中に発話を記録しました")
	}
}

// 長い発話や応答の途中で、まどろみに戻らない。
func TestOngoingConversationExtendsAwake(t *testing.T) {
	for _, activity := range []string{"speech", "response", "playback"} {
		t.Run(activity, func(t *testing.T) {
			store, _ := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
			now := time.Now()
			store.SetRequired(true, now)
			store.Wake(now)
			s := newTestStage(t)
			s.cfg.WakeMode = store
			s.wakeModeRequired = true
			switch activity {
			case "speech":
				s.speaking = true
			case "response":
				s.active = "response"
			case "playback":
				s.pendingOutput = map[string]bool{"item": true}
				s.items = map[string]*assistantItem{"item": {generation: s.cfg.Generation.Current()}}
			}
			s.tick(context.Background(), now.Add(59*time.Second))
			until := store.Snapshot(now.Add(60 * time.Second)).AwakeUntil
			if until == nil || !until.Equal(now.Add(119*time.Second)) {
				t.Fatal("会話中に半覚醒が延長されません", until)
			}
		})
	}
}
