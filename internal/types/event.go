package types

import (
	"encoding/json"
	"reflect"
	"time"

	"github.com/pion/webrtc/v4/pkg/media"
)

// Event はイベントグラフを流れるもの。型がそのまま種類になる。
// イベントの型は Event を接頭辞にし、ほかでも使うデータの型を埋め込んで包む。
type Event interface{ isEvent() }

// EventName は転送ログなどに出すイベントの名前（型名）を返す。
func EventName(e Event) string {
	if e == nil {
		return "<nil>"
	}
	return reflect.TypeOf(e).Name()
}

// Is は e が T のイベントかどうかを返す。
func Is[T Event](e Event) bool {
	_, ok := e.(T)
	return ok
}

// EventSpeechStart・EventSpeechEnd は、Realtime の音声区間検出が話し始め・話し終わりを検出したことを表す。
type EventSpeechStart struct{}
type EventSpeechEnd struct{}
type EventRealtimeStatus struct{ RealtimeStatus }

// EventVADWaiting は、受け持つ端末でローカルの発話検知を待っていることを伝える。
type EventVADWaiting struct {
	PeerID  string
	Waiting bool
}

func (EventVADWaiting) isEvent() {}

type EventRTCSignal struct{ RTCSignal }
type EventRTCPeerAudioFrame struct{ RTCPeerAudioFrame }
type EventRTCPeerOutputSink struct{ RTCPeerOutputSink }
type EventResponseText struct{ ResponseText }
type EventGenerationChanged struct{ GenerationChanged }
type EventTimelineItem struct{ TimelineItem }
type EventPlayableSpeech struct{ PlayableSpeech }
type EventAgentTimelineEnd struct{ AgentTimelineEnd }

// EventAudioFrame は再生へ送る音声のフレーム。EventAudioSent は送り終えたフレームの通知。
type EventAudioFrame struct{ AudioFrame }
type EventAudioSent struct {
	AudioFrame
	// Playback は、応答の最後のRTPパケットを送った端末と、そのパケットの位置。
	Playback *PlaybackPoint
}

type PlaybackPoint struct {
	PeerID            string
	SelectionRevision uint64
	SSRC, Timestamp   uint32
}

type EventPlaybackMarker struct {
	PlaybackPoint
	ReplyID      string
	GenerationID GenerationID
}

type EventPlaybackAcknowledged struct {
	ReplyID           string
	PeerID            string
	SelectionRevision uint64
	GenerationID      GenerationID
}

func (EventPlaybackMarker) isEvent()       {}
func (EventPlaybackAcknowledged) isEvent() {}

func (EventSpeechStart) isEvent()       {}
func (EventSpeechEnd) isEvent()         {}
func (EventRealtimeStatus) isEvent()    {}
func (EventRTCSignal) isEvent()         {}
func (EventRTCPeerAudioFrame) isEvent() {}
func (EventRTCPeerOutputSink) isEvent() {}
func (EventResponseText) isEvent()      {}
func (EventGenerationChanged) isEvent() {}
func (EventTimelineItem) isEvent()      {}
func (EventPlayableSpeech) isEvent()    {}
func (EventAgentTimelineEnd) isEvent()  {}
func (EventAudioFrame) isEvent()        {}
func (EventAudioSent) isEvent()         {}

type RTCPeerAudioFrame struct {
	PeerID     string
	Samples    []int16
	PCM        []byte
	SampleRate int
	Channels   int
	DurationMs int
	CapturedAt time.Time
}

type RTCPeerOutputWriter interface {
	WriteSample(sample media.Sample) error
}

type RTCPeerOutputSink struct {
	PeerID       string
	Writer       RTCPeerOutputWriter
	Playback     func() (ssrc, timestamp uint32, ok bool)
	OpusChannels int
	Connected    bool
}

// ToolRequest はツール1回分の呼び出し。頭脳AIとスケジュールのスクリプトが、ツールの実行器（execution.Executor）に渡す。
type ToolRequest struct {
	ToolCallID   string
	Name         string
	Arguments    json.RawMessage
	GenerationID GenerationID
}
