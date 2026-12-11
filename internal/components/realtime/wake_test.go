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
	r.wait("session.update")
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
	r.node.Upstream <- frame
	s.Wake()
	r.node.Upstream <- frame
	r.wait("input_audio_buffer.append")
	r.utterance("followup")
	r.wait("response.create")
	// 会話中が終わると接続は維持したまま、未確定の音声を捨てて音声を送らなくなる。
	if _, err := s.SetRequired(true); err != nil {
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
	r.node.Upstream <- frame
	r.wait("input_audio_buffer.append")
	// 会話の時計が、半覚醒の継続時間だけ会話がなかったと判断して呼ぶ。
	wakemode.DozeAction{Store: store}.Run(r.ctx)
	r.node.Upstream <- frame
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
	if len(s.transcription.Downstream) != 0 {
		t.Fatal("まどろみ中に合図を出しました")
	}
	store.Wake()
	s.noticeAwake(context.Background())
	s.noticeAwake(context.Background())
	if len(s.transcription.Downstream) != 1 || !types.Is[types.EventConversationActive](<-s.transcription.Downstream) {
		t.Fatal("半覚醒になった合図を1回だけ出す必要があります")
	}
}

// リマインダーは生成や読み上げの待機中には起こさず、応答を始めるときに起こす。
// 既に半覚醒の場合も、今回の話しかけから時計を数え直す。
func TestReminderWakesAtResponseStart(t *testing.T) {
	for _, mode := range []string{"まどろみ", "半覚醒", "通常", "ストアなし"} {
		t.Run(mode, func(t *testing.T) {
			s := newTestStage(t)
			if mode != "ストアなし" {
				store, err := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
				if err != nil {
					t.Fatal(err)
				}
				if _, err := store.SetRequired(mode != "通常"); err != nil {
					t.Fatal(err)
				}
				if mode == "半覚醒" {
					store.Wake()
					s.awake = true
				}
				s.cfg.WakeMode = store
			}
			s.items["playing"] = &assistantItem{generation: s.cfg.Generation.Current()}
			s.pendingOutput["playing"] = true
			s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{Notice: "休憩の時間です", NewGeneration: true, Wake: true}})
			noCommand(t, s)
			if mode == "まどろみ" && !s.cfg.WakeMode.Snapshot().Gated() {
				t.Fatal("読み上げを待っている間に起こしました")
			}
			if len(s.transcription.Downstream) != 0 {
				t.Fatal("待機中に時計を進めました")
			}
			delete(s.pendingOutput, "playing")
			s.maybeRespond(context.Background())
			popResponse(t, s)
			s.noticeAwake(context.Background())
			active := 0
			for len(s.transcription.Downstream) > 0 {
				if types.Is[types.EventConversationActive](<-s.transcription.Downstream) {
					active++
				}
			}
			if mode == "まどろみ" || mode == "半覚醒" {
				if !s.cfg.WakeMode.Snapshot().Awake || active != 1 {
					t.Fatal("半覚醒と時計の更新が必要です")
				}
			} else if active != 0 || (s.cfg.WakeMode != nil && s.cfg.WakeMode.Snapshot().Awake) {
				t.Fatal("通常モードで半覚醒にしました")
			}
		})
	}
}

func TestResponseWithoutWakeKeepsDozing(t *testing.T) {
	store, err := wakemode.NewStore(filepath.Join(t.TempDir(), "mode.json"), wakemode.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetRequired(true); err != nil {
		t.Fatal(err)
	}
	s := newTestStage(t)
	s.cfg.WakeMode = store
	s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{Notice: "リマインダー以外の結果", NewGeneration: true}})
	popResponse(t, s)
	if !store.Snapshot().Gated() {
		t.Fatal("リマインダー以外の応答で起こしました")
	}
	for len(s.transcription.Downstream) > 0 {
		if types.Is[types.EventConversationActive](<-s.transcription.Downstream) {
			t.Fatal("リマインダー以外の応答で時計を進めました")
		}
	}
}
