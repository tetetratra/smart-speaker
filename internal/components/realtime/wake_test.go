package realtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/testutil"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestDozingIgnoresSpeechWithoutRecording(t *testing.T) {
	store, _ := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
	store.SetRequired(true)
	r := newRig(t, func(c *Config) { c.WakeMode = store })
	for _, kind := range []string{"input_audio_buffer.speech_started", "input_audio_buffer.speech_stopped", "input_audio_buffer.committed"} {
		r.send(map[string]any{"type": kind, "item_id": "meeting"})
	}
	r.wait("conversation.item.delete")
	if len(r.records()) != 0 || !store.Snapshot().Gated() {
		t.Fatal("まどろみ中の音声に反応しました")
	}
}

// 頭脳AIのツールでまどろみモードが解除されたら、接続を作り直して、通常の発話にも応答できるようにする。
func TestRequiredModeChangedOutsideIsAppliedToSession(t *testing.T) {
	store, err := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.SetRequired(true); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, func(c *Config) { c.WakeMode = store })
	if _, err = store.SetRequired(false); err != nil {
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
	s.SetRequired(true)
	r := newRig(t, func(c *Config) { c.WakeMode = s })
	frame := types.EventRTCPeerAudioFrame{RTCPeerAudioFrame: types.RTCPeerAudioFrame{PeerID: "test", PCM: make([]byte, 1920), SampleRate: 48000, Channels: 1}}
	r.node.Input.Push(frame)
	s.Wake()
	r.node.Input.Push(frame)
	r.wait("input_audio_buffer.append")
	r.utterance("followup")
	r.wait("response.create")
	// 会話中が終わると接続は維持したまま、未確定の音声を捨てて音声を送らなくなる。
	if _, err := s.SetRequired(true); err != nil {
		t.Fatal(err)
	}
	r.node.Input.Push(frame)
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

// まどろみに戻ったら、クラウドに音声を送らず、残った音声も捨てる。
func TestDozeStopsAudio(t *testing.T) {
	store, err := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	store.SetRequired(true)
	r := newRig(t, func(c *Config) { c.WakeMode = store })
	store.Wake()
	frame := types.EventRTCPeerAudioFrame{RTCPeerAudioFrame: types.RTCPeerAudioFrame{PeerID: "test", PCM: make([]byte, 1920), SampleRate: 48000, Channels: 1}}
	r.node.Input.Push(frame)
	r.wait("input_audio_buffer.append")
	// 会話の時計が、半覚醒の継続時間だけ会話がなかったと判断して呼ぶ。
	wakemode.DozeAction{Store: store}.Run(r.ctx)
	r.node.Input.Push(frame)
	r.wait("input_audio_buffer.clear")
	r.send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "expired"})
	r.wait("conversation.item.delete")
	if len(r.records()) != 0 {
		t.Fatal("まどろみ中に発話を記録しました")
	}
}

// タップなどで半覚醒になったら、会話の時計を進める合図を1回だけ出す。話さなくても、時計がまどろみに戻せるようにするため。
func TestWakeSendsConversationActiveOnce(t *testing.T) {
	store, _ := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
	store.SetRequired(true)
	s := newTestStage(t)
	s.cfg.WakeMode = store
	s.wakeModeRequired = true
	s.noticeAwake(context.Background())
	if s.transcription.Output.Len() != 0 {
		t.Fatal("まどろみ中に合図を出しました")
	}
	store.Wake()
	s.noticeAwake(context.Background())
	s.noticeAwake(context.Background())
	if s.transcription.Output.Len() != 1 || !types.Is[types.EventConversationActive](testutil.Receive(t, s.transcription.Output)) {
		t.Fatal("半覚醒になった合図を1回だけ出す必要があります")
	}
}
