package realtime

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// displayFrame は、端末 peer から届いた音声。中身を value で埋めて、どの端末の音声が送られたかを見分ける。
func displayFrame(peer string, value byte) types.EventRTCPeerAudioFrame {
	return types.EventRTCPeerAudioFrame{RTCPeerAudioFrame: types.RTCPeerAudioFrame{PeerID: peer, PCM: bytes.Repeat([]byte{value}, 960), SampleRate: openAIInputSampleRate, Channels: 1}}
}

func (r *rig) waitAppend(value byte) {
	r.t.Helper()
	audio, _ := base64.StdEncoding.DecodeString(r.wait("input_audio_buffer.append")["audio"].(string))
	if len(audio) == 0 || audio[0] != value {
		r.t.Fatalf("受け持つ端末の音声ではありません: %v", audio[:min(len(audio), 4)])
	}
}

// 会話の音声を受け持つ端末の音声だけを送り、受け持つ端末が替わったら、前の端末の未確定の音声を捨てる。
func TestOnlyActiveDisplayAudioIsSent(t *testing.T) {
	displays := display.NewStore()
	displays.Join("se", "SE")
	displays.Join("e16", "16e")
	r := newRigWithSpeech(t, func(c *Config) { c.Display = displays })

	// 選択がないので、最後に接続した 16e が受け持ち、SE の音声は送らない。
	r.node.Upstream <- displayFrame("se", 1)
	r.node.Upstream <- displayFrame("e16", 2)
	r.waitAppend(2)

	// SE に切り替えると、次の音声で前の端末（16e）の未確定の音声を捨て、SE の音声だけを送る。
	if err := displays.Select("SE"); err != nil {
		t.Fatal(err)
	}
	r.node.Upstream <- displayFrame("e16", 2)
	r.wait("input_audio_buffer.clear")
	r.node.Upstream <- displayFrame("se", 1)
	r.waitAppend(1)

	// cleared が届くまでの発話の始まり・確定は、捨てた 16e の音声のものなので受け付けず、会話からも消す。
	r.send(map[string]any{"type": "input_audio_buffer.speech_started", "item_id": "old"})
	r.send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "old"})
	if got := r.wait("conversation.item.delete"); got["item_id"] != "old" {
		t.Fatal(got)
	}
	r.send(map[string]any{"type": "input_audio_buffer.cleared"})
	// 捨てたあとは、SE の発話を通常どおり扱う。
	r.utterance("new")
	r.event(types.EventSpeechStart{})
	r.event(types.EventSpeechEnd{})
}

// 続けて2回切り替えたら、2つ目の cleared が届くまで、捨てた音声の発話を受け付けない。
func TestDisplaySwitchedTwiceWaitsForBothCleared(t *testing.T) {
	displays := display.NewStore()
	displays.Join("se", "SE")
	displays.Join("e16", "16e")
	r := newRigWithSpeech(t, func(c *Config) { c.Display = displays })
	r.node.Upstream <- displayFrame("e16", 2)
	r.waitAppend(2)

	for _, name := range []string{"SE", "16e"} {
		if err := displays.Select(name); err != nil {
			t.Fatal(err)
		}
		r.node.Upstream <- displayFrame("e16", 2)
		r.wait("input_audio_buffer.clear")
	}
	r.send(map[string]any{"type": "input_audio_buffer.cleared"})
	r.send(map[string]any{"type": "input_audio_buffer.committed", "item_id": "old"})
	if got := r.wait("conversation.item.delete"); got["item_id"] != "old" {
		t.Fatal(got)
	}
	r.send(map[string]any{"type": "input_audio_buffer.cleared"})
	r.utterance("new")
	r.event(types.EventSpeechStart{})
	r.event(types.EventSpeechEnd{})
}
