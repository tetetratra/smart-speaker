package rtcpeer

import (
	"log"
	"strings"
	"sync"

	"github.com/pion/interceptor"
	"github.com/pion/webrtc/v4"

	types "github.com/tetetratra/smart-speaker/internal/types"
)

type peerState struct {
	id string
	mu sync.Mutex

	peer         *webrtc.PeerConnection
	track        *webrtc.TrackLocalStaticSample
	pendingICE   []webrtc.ICECandidateInit
	connected    bool
	opusChannels int
}

func (s *stage) handleSignal(sig types.RTCSignal) {
	switch sig.Type {
	case "webrtc.offer":
		s.handleOffer(sig)
	case "webrtc.answer":
		s.handleAnswer(sig)
	case "webrtc.ice":
		s.handleICE(sig)
	case "webrtc.close":
		// WebSocketは維持し、既存のpeer終了経路だけを使う。
		s.resetPeer(s.getPeer(normalizeClientID(sig.ClientID)))
	}
}

func (s *stage) handleOffer(sig types.RTCSignal) {
	clientID := normalizeClientID(sig.ClientID)
	peerState := s.getOrCreatePeer(clientID)
	s.resetPeer(peerState)

	playback := &outboundRTP{}
	peer, err := newPeerConnection(s.cfg.IceAdvertiseIPs, playback)
	if err != nil {
		log.Printf("rtc: peer create error: %v", err)
		return
	}

	opusChannels := parseOpusChannels(sig.SDP)
	var track *webrtc.TrackLocalStaticSample
	if !s.cfg.InputOnly {
		track, err = webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: webrtcSampleRate, Channels: uint16(opusChannels)}, "audio", "smart-speaker")
		if err != nil {
			peer.Close()
			return
		}
		sender, err := peer.AddTrack(track)
		if err != nil {
			peer.Close()
			return
		}
		registerSelectedCandidatePairLogger(clientID, sender)
	}

	peer.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		init := c.ToJSON()
		s.emit(types.EventRTCSignal{RTCSignal: types.RTCSignal{
			Type: "webrtc.ice",
			Candidate: &types.RTCIceCandidate{
				Candidate:     init.Candidate,
				SDPMid:        init.SDPMid,
				SDPMLineIndex: init.SDPMLineIndex,
			},
			ClientID: clientID,
		}})
	})
	peer.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		log.Printf("rtcpeer: connection state=%s client_id=%s", state.String(), clientID)
		s.handleConnectionState(peerState, peer, state)
	})
	peer.OnTrack(func(trackRemote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		go s.handleIncomingTrack(clientID, trackRemote)
	})

	peerState.mu.Lock()
	peerState.peer = peer
	peerState.track = track
	peerState.connected = true
	peerState.opusChannels = opusChannels
	peerState.mu.Unlock()
	s.emit(types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{
		PeerID: clientID, Writer: track, Playback: playback.point, OpusChannels: opusChannels, Connected: true,
	}})

	if err := peer.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  sig.SDP,
	}); err != nil {
		log.Printf("rtcpeer: set remote desc error: %v", err)
		return
	}
	peerState.mu.Lock()
	pendingICE := append([]webrtc.ICECandidateInit(nil), peerState.pendingICE...)
	peerState.pendingICE = nil
	peerState.mu.Unlock()
	for _, cand := range pendingICE {
		if err := peer.AddICECandidate(cand); err != nil {
			log.Printf("rtcpeer: add pending ice error: %v", err)
		}
	}

	answer, err := peer.CreateAnswer(nil)
	if err != nil {
		log.Printf("rtcpeer: create answer error: %v", err)
		return
	}
	if err := peer.SetLocalDescription(answer); err != nil {
		log.Printf("rtcpeer: set local desc error: %v", err)
		return
	}
	s.emit(types.EventRTCSignal{RTCSignal: types.RTCSignal{
		Type:     "webrtc.answer",
		SDP:      answer.SDP,
		ClientID: clientID,
	}})
}

func newPeerConnection(iceAdvertiseIPs []string, playback *outboundRTP) (*webrtc.PeerConnection, error) {
	var m webrtc.MediaEngine
	if err := m.RegisterDefaultCodecs(); err != nil {
		return nil, err
	}
	var i interceptor.Registry
	if err := webrtc.RegisterDefaultInterceptors(&m, &i); err != nil {
		return nil, err
	}
	if playback != nil {
		i.Add(playback)
	}
	var s webrtc.SettingEngine
	icePortMin := uint16(50000)
	icePortMax := uint16(50100)
	if err := s.SetEphemeralUDPPortRange(icePortMin, icePortMax); err != nil {
		return nil, err
	}
	if len(iceAdvertiseIPs) > 0 {
		if err := s.SetICEAddressRewriteRules(webrtc.ICEAddressRewriteRule{
			External:        iceAdvertiseIPs,
			AsCandidateType: webrtc.ICECandidateTypeSrflx,
			Mode:            webrtc.ICEAddressRewriteAppend,
			Networks:        []webrtc.NetworkType{webrtc.NetworkTypeUDP4},
		}); err != nil {
			return nil, err
		}
	}
	api := webrtc.NewAPI(
		webrtc.WithMediaEngine(&m),
		webrtc.WithInterceptorRegistry(&i),
		webrtc.WithSettingEngine(s),
	)
	return api.NewPeerConnection(webrtc.Configuration{})
}

func registerSelectedCandidatePairLogger(clientID string, sender *webrtc.RTPSender) {
	if sender == nil {
		return
	}
	transport := sender.Transport()
	if transport == nil {
		return
	}
	iceTransport := transport.ICETransport()
	if iceTransport == nil {
		return
	}
	iceTransport.OnSelectedCandidatePairChange(func(pair *webrtc.ICECandidatePair) {
		if pair == nil || pair.Local == nil || pair.Remote == nil {
			return
		}
		log.Printf(
			"rtcpeer: selected ICE pair client_id=%s local=%s:%d/%s/%s remote=%s/%s",
			clientID,
			pair.Local.Address,
			pair.Local.Port,
			pair.Local.Typ.String(),
			pair.Local.Protocol.String(),
			pair.Remote.Typ.String(),
			pair.Remote.Protocol.String(),
		)
	})
}

func (s *stage) handleAnswer(sig types.RTCSignal) {
	clientID := normalizeClientID(sig.ClientID)
	peerState := s.getPeer(clientID)
	if peerState == nil {
		return
	}
	peerState.mu.Lock()
	peer := peerState.peer
	peerState.mu.Unlock()
	if peer == nil {
		return
	}
	if err := peer.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer,
		SDP:  sig.SDP,
	}); err != nil {
		log.Printf("rtcpeer: set remote answer error: %v", err)
	}
}

func (s *stage) handleICE(sig types.RTCSignal) {
	if sig.Candidate == nil {
		return
	}
	clientID := normalizeClientID(sig.ClientID)
	init := webrtc.ICECandidateInit{
		Candidate:     sig.Candidate.Candidate,
		SDPMid:        sig.Candidate.SDPMid,
		SDPMLineIndex: sig.Candidate.SDPMLineIndex,
	}
	peerState := s.getOrCreatePeer(clientID)
	peerState.mu.Lock()
	defer peerState.mu.Unlock()
	if peerState.peer == nil {
		peerState.pendingICE = append(peerState.pendingICE, init)
		return
	}
	if err := peerState.peer.AddICECandidate(init); err != nil {
		log.Printf("rtcpeer: add ice error: %v", err)
	}
}

func parseOpusChannels(sdp string) int {
	lines := strings.Split(sdp, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "a=rtpmap:") && strings.Contains(line, "opus/48000/") {
			parts := strings.Split(line, "opus/48000/")
			if len(parts) < 2 {
				break
			}
			ch := strings.TrimSpace(parts[1])
			if ch == "1" {
				return 1
			}
			if ch == "2" {
				return 2
			}
		}
	}
	return webrtcChannels
}

func normalizeClientID(clientID string) string {
	id := strings.TrimSpace(clientID)
	if id == "" {
		return "default"
	}
	return id
}

func (s *stage) getPeer(id string) *peerState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.peers == nil {
		return nil
	}
	return s.peers[id]
}

func (s *stage) getOrCreatePeer(id string) *peerState {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.peers == nil {
		s.peers = map[string]*peerState{}
	}
	if peer, ok := s.peers[id]; ok && peer != nil {
		return peer
	}
	peer := &peerState{id: id}
	s.peers[id] = peer
	return peer
}

// 同じWebSocketで音声接続を張り直すと、閉じたPeerの通知が新しいPeerの後から届く。
// 旧Peerからの失敗で新しい出力先を削除しないよう、現在のPeerに対する通知だけを反映する。
func (s *stage) handleConnectionState(peer *peerState, connection *webrtc.PeerConnection, state webrtc.PeerConnectionState) {
	if state != webrtc.PeerConnectionStateClosed && state != webrtc.PeerConnectionStateFailed {
		return
	}
	peer.mu.Lock()
	defer peer.mu.Unlock()
	if peer.peer != connection || !peer.connected {
		return
	}
	peer.connected = false
	s.emitPeerOutputSink(peer.id, nil, peer.opusChannels, false)
}

func (s *stage) resetPeer(peer *peerState) {
	if peer == nil {
		return
	}
	peer.mu.Lock()
	old := peer.peer
	peer.peer = nil
	peer.track = nil
	peer.pendingICE = nil
	peer.connected = false
	s.emitPeerOutputSink(peer.id, nil, peer.opusChannels, false)
	peer.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
}

func (s *stage) resetAllPeersLocked() {
	for _, peer := range s.peers {
		s.resetPeer(peer)
	}
	s.peers = nil
}

func (s *stage) emitPeerOutputSink(peerID string, writer types.RTCPeerOutputWriter, opusChannels int, connected bool) {
	s.emit(types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{
		PeerID:       peerID,
		Writer:       writer,
		OpusChannels: opusChannels,
		Connected:    connected,
	}})
}
