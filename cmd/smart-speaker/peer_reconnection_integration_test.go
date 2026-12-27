package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/rtcout"
	"github.com/tetetratra/smart-speaker/internal/components/rtcpeer"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
	opus "gopkg.in/hraban/opus.v2"
	"nhooyr.io/websocket"
)

// #652: 画面WebSocketと音声Peerの寿命は別。再offerを同じソケットで
// 繰り返し、古いPeerを閉じても、新しいPeerまで音声が届くことを確認する。
func TestRepeatedAudioPeerReplacementOnSameWebSocket(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	displays := display.NewStore()
	server, chat, err := buildHTTPServer(app.Config{WebDistDir: t.TempDir()}, nil, runtimeServices{Displays: displays})
	if err != nil {
		t.Fatal(err)
	}
	peerNode, err := rtcpeer.NewStage(rtcpeer.Config{})
	if err != nil {
		t.Fatal(err)
	}
	output, err := rtcout.NewStage(rtcout.Config{Display: displays})
	if err != nil {
		t.Fatal(err)
	}
	// 音声合成済みのPCMだけを作り、実際のrtcout・rtcpeer・画面接続を使う。
	source := &graph.Stage{Downstream: make(chan types.Event)}
	source.Run = func(ctx context.Context) { defer close(source.Downstream); <-ctx.Done() }
	ready := make(chan struct{})
	runChat := chat.Run
	chat.Run = func(ctx context.Context) { runChat(ctx); close(ready) }
	g := graph.New()
	wireGraph(g, appStages{chat: chat, rtcpeer: peerNode, pace: source, output: output})
	graphDone := make(chan error, 1)
	go func() { graphDone <- g.Run(ctx) }()
	defer func() { cancel(); <-graphDone; _ = g.Close() }()
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	httpSrv := httptest.NewServer(server.Handler)
	defer httpSrv.Close()
	browser, _, err := websocket.Dial(ctx, strings.Replace(httpSrv.URL, "http", "ws", 1)+"/ws/chat", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer browser.CloseNow()
	type signal struct {
		Type, SDP string
		Candidate webrtc.ICECandidateInit
	}
	messages := make(chan signal, 128)
	readErr := make(chan error, 1)
	go func() {
		for {
			_, data, err := browser.Read(ctx)
			if err != nil {
				readErr <- err
				return
			}
			var msg signal
			if err = json.Unmarshal(data, &msg); err != nil {
				readErr <- err
				return
			}
			select {
			case messages <- msg:
			case <-ctx.Done():
				return
			}
		}
	}()
	var oldPeer *webrtc.PeerConnection
	var selectedID string
	for attempt := 1; attempt <= 3; attempt++ {
		peer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			t.Fatal(err)
		}
		defer peer.Close()
		track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "mic", fmt.Sprintf("browser-%d", attempt))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = peer.AddTrack(track); err != nil {
			t.Fatal(err)
		}
		connected := make(chan struct{})
		var once sync.Once
		peer.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
			if state == webrtc.PeerConnectionStateConnected {
				once.Do(func() { close(connected) })
			}
		})
		decoded := make(chan error, 1)
		peer.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
			packet, _, err := remote.ReadRTP()
			if err == nil {
				var decoder *opus.Decoder
				decoder, err = opus.NewDecoder(48000, 2)
				if err == nil {
					var n int
					n, err = decoder.Decode(packet.Payload, make([]int16, 1920))
					if err == nil && n != 960 {
						err = fmt.Errorf("Opusフレーム長=%d want=960", n)
					}
				}
			}
			decoded <- err
		})
		offer, err := peer.CreateOffer(nil)
		if err != nil {
			t.Fatal(err)
		}
		gathering := webrtc.GatheringCompletePromise(peer)
		if err = peer.SetLocalDescription(offer); err != nil {
			t.Fatal(err)
		}
		select {
		case <-gathering:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		raw, _ := json.Marshal(map[string]string{"type": "webrtc.offer", "sdp": peer.LocalDescription().SDP})
		if err = browser.Write(ctx, websocket.MessageText, raw); err != nil {
			t.Fatal(err)
		}
		var pending []webrtc.ICECandidateInit
		waiting := true
		for waiting {
			select {
			case <-connected:
				waiting = false
			case msg := <-messages:
				switch msg.Type {
				case "webrtc.answer":
					if err = peer.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: msg.SDP}); err != nil {
						t.Fatal(err)
					}
					for _, ice := range pending {
						if err = peer.AddICECandidate(ice); err != nil {
							t.Fatal(err)
						}
					}
					pending = nil
				case "webrtc.ice":
					if peer.RemoteDescription() == nil {
						pending = append(pending, msg.Candidate)
					} else if err = peer.AddICECandidate(msg.Candidate); err != nil {
						t.Fatal(err)
					}
				}
			case err := <-readErr:
				t.Fatal("画面WebSocketが切れた", err)
			case <-ctx.Done():
				t.Fatalf("%d回目の音声Peerが接続できない: %v", attempt, ctx.Err())
			}
		}
		if oldPeer != nil {
			if err = oldPeer.Close(); err != nil {
				t.Fatal(err)
			}
		}
		// 3回とも同じ画面端末のIDで、一覧に余分な端末を増やさない。
		if devices := displays.Snapshot(); len(devices) != 1 {
			t.Fatal("同一画面で端末の重複", devices)
		}
		if selectedID == "" {
			selectedID = displays.Active()
		}
		if selectedID == "" || displays.Active() != selectedID {
			t.Fatal("音声Peer交換で会話端末が切り替わった")
		}
		// クライアントのconnected通知直後は、相手側の音声トラックへの
		// bindが済んでいないことがある。実際の読み上げと同じ間隔で送信し、
		// 新しいPeerで復号できるまで（期限付きで）確認する。
		func() {
			receiveCtx, stop := context.WithTimeout(ctx, 6*time.Second)
			defer stop()
			ticker := time.NewTicker(20 * time.Millisecond)
			defer ticker.Stop()
			for i := 0; ; i++ {
				select {
				case err := <-decoded:
					if err != nil {
						t.Fatalf("%d回目の音声の復号: %v", attempt, err)
					}
					return
				case <-ticker.C:
					frame := types.AudioFrame{Audio: base64.StdEncoding.EncodeToString(make([]byte, 960)), SampleRate: 24000, GenerationID: 1, ItemID: fmt.Sprintf("audio-%d", attempt), Sequence: i}
					select {
					case source.Downstream <- types.EventAudioFrame{AudioFrame: frame}:
					case <-receiveCtx.Done():
						t.Fatalf("%d回目の音声送信が止まった: %v", attempt, receiveCtx.Err())
					}
				case <-receiveCtx.Done():
					t.Fatalf("%d回目の音声が届かない: %v", attempt, receiveCtx.Err())
				}
			}
		}()
		oldPeer = peer
	}
}
