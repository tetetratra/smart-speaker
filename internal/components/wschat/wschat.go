package wschat

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/features/conversation"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/screencapture"
	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/graph"
	types "github.com/tetetratra/smart-speaker/internal/types"
	"github.com/tetetratra/smart-speaker/internal/wskeepalive"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

// NewStage registers /ws/chat on the provided mux and returns a stage that
// pushes graph events to the connected client, and receives WebRTC signaling
// messages from the client.
// displays には接続した端末を登録し、端末の一覧と選択の変更を各接続へ送る。nil なら端末を扱わない。
func NewStage(mux *http.ServeMux, displays *display.Store, operations screenoperation.Recorder, frontendVersion string, screens screenupdates.Config, capture *screencapture.Sessions) *graph.Stage {
	holder := &connHolder{}
	c := &chatWS{
		upstream:        make(chan types.Event),
		downstream:      make(chan types.Event),
		holder:          holder,
		displays:        displays,
		operations:      operations,
		frontendVersion: frontendVersion,
		screens:         screens,
		capture:         capture,
	}
	mux.HandleFunc("/ws/chat", c.handleWS)
	c.node = &graph.Stage{
		Upstream:   c.upstream,
		Downstream: c.downstream,
		Run:        c.run,
		CloseFn:    c.close,
	}
	return c.node
}

type connHolder struct {
	mu    sync.RWMutex
	conns map[string]*websocket.Conn
	stops map[string]func()
}

func (h *connHolder) add(id string, c *websocket.Conn, stop func()) {
	h.mu.Lock()
	if h.conns == nil {
		h.conns = map[string]*websocket.Conn{}
		h.stops = map[string]func(){}
	}
	h.conns[id] = c
	h.stops[id] = stop
	h.mu.Unlock()
}

func (h *connHolder) remove(id string) {
	h.mu.Lock()
	if h.conns != nil {
		if conn, ok := h.conns[id]; ok {
			h.stops[id]()
			conn.Close(websocket.StatusNormalClosure, "bye")
			delete(h.conns, id)
			delete(h.stops, id)
		}
	}
	h.mu.Unlock()
}

func (h *connHolder) get(id string) *websocket.Conn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.conns == nil {
		return nil
	}
	return h.conns[id]
}

func (h *connHolder) snapshot() map[string]*websocket.Conn {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.conns == nil {
		return nil
	}
	out := make(map[string]*websocket.Conn, len(h.conns))
	for id, conn := range h.conns {
		out[id] = conn
	}
	return out
}

func (h *connHolder) clearAll() {
	h.mu.Lock()
	if h.conns != nil {
		for id, conn := range h.conns {
			h.stops[id]()
			conn.Close(websocket.StatusNormalClosure, "bye")
			delete(h.conns, id)
			delete(h.stops, id)
		}
	}
	h.mu.Unlock()
}

type chatWS struct {
	frontendVersion string
	screens         screenupdates.Config
	capture         *screencapture.Sessions
	node            *graph.Stage
	upstream        chan types.Event
	downstream      chan types.Event
	holder          *connHolder
	displays        *display.Store
	operations      screenoperation.Recorder
	once            sync.Once
	ctx             context.Context
	cancel          context.CancelFunc
	closerWG        sync.WaitGroup
	nextConnID      uint64
	playbackMu      sync.Mutex
	playback        pendingPlayback
}

func (c *chatWS) run(ctx context.Context) {
	c.ctx, c.cancel = context.WithCancel(ctx)
	c.closerWG.Add(1)
	go func() {
		defer c.closerWG.Done()
		c.consume(c.ctx)
	}()
}

func (c *chatWS) consume(ctx context.Context) {
	for {
		evt, ok := c.node.Receive(ctx)
		if !ok {
			return
		}
		c.handleEvent(ctx, evt)
	}

}

func (c *chatWS) handleEvent(ctx context.Context, evt types.Event) {
	if marker, ok := evt.(types.EventPlaybackMarker); ok {
		c.sendPlaybackMarker(ctx, marker)
		return
	}
	msg, targetID, ok := messageForEvent(evt)
	if !ok {
		return
	}
	c.writeMessage(ctx, msg, targetID)
}

func messageForEvent(evt types.Event) (map[string]any, string, bool) {
	msg := map[string]any{}
	targetID := ""
	switch ev := evt.(type) {
	case types.EventAudioSent:
		p := ev.AudioFrame
		if !p.End && p.Sequence != 0 {
			return nil, "", false
		}
		// 音声はWebRTCで送り、画面には区間の開始と終了だけ通知する。
		msg = map[string]any{"type": "playback_progress", "generation_id": uint64(p.GenerationID), "segment_id": p.SegmentID, "text": p.Text, "end": p.End}
		if p.SegmentDuration > 0 {
			msg["duration_ms"] = p.SegmentDuration.Milliseconds()
		}
	case types.EventGenerationChanged:
		p := ev.GenerationChanged
		msg = map[string]any{"type": "playback_stop", "generation_id": uint64(p.GenerationID)}
	case types.EventVADWaiting:
		targetID = ev.PeerID
		msg = map[string]any{"type": "vad_waiting", "waiting": ev.Waiting}
	case types.EventRealtimeStatus:
		p := ev.RealtimeStatus
		msg = map[string]any{"type": "realtime_status", "status": p.Status}

	case types.EventRTCSignal:
		sig := ev.RTCSignal
		targetID = sig.ClientID
		msg = map[string]any{
			"type":      sig.Type,
			"sdp":       sig.SDP,
			"candidate": sig.Candidate,
		}
	case types.EventSpeechStart:
		msg = map[string]any{"type": "speech_start"}
	case types.EventSpeechEnd:
		msg = map[string]any{"type": "speech_end"}
	case types.EventVoiceDecision:
		msg = map[string]any{"type": "user_utterance", "text": ev.Record.TextRecord().Text, "generation_id": ev.GenerationID}
	case types.EventConversationRecordAdded:
		record := conversation.RecordMessage(ev.ConversationInput)
		msg = map[string]any{"type": "conversation_records", "records": []map[string]any{record}, "current_conversation_start_id": ev.CurrentConversationStartID}
	default:
		return nil, "", false
	}
	return msg, targetID, true
}

func (c *chatWS) writeMessage(ctx context.Context, msg map[string]any, targetID string) bool {
	data, err := json.Marshal(msg)
	if err != nil || c.holder == nil {
		return false
	}
	conns := c.holder.snapshot()
	if targetID != "" {
		conns = map[string]*websocket.Conn{targetID: c.holder.get(targetID)}
	}
	sent := false
	for _, conn := range conns {
		if conn == nil {
			continue
		}
		writeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := conn.Write(writeCtx, websocket.MessageText, data)
		cancel()
		if err == nil {
			sent = true
		}
	}
	return sent
}

func (c *chatWS) handleWS(rw http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(rw, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		log.Printf("wschat accept error: %v", err)
		return
	}
	// ほかの通知が届く前に、音声接続の準備に使う画面の ID を送る。
	writeCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	err = wsjson.Write(writeCtx, conn, map[string]any{"type": "frontend_version", "version": c.frontendVersion})
	cancel()
	if err != nil {
		conn.CloseNow()
		return
	}
	stopKeepalive := wskeepalive.Start(r.Context(), conn)
	defer stopKeepalive()
	connID := fmt.Sprintf("ws-%d", atomic.AddUint64(&c.nextConnID, 1))
	if c.holder != nil {
		c.holder.add(connID, conn, stopKeepalive)
	}
	defer func() {
		c.clearPlayback(connID)
		if c.holder != nil {
			c.holder.remove(connID)
		}
	}()
	screen := c.screens.Open(r, func(message map[string]any) {
		writeCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := wsjson.Write(writeCtx, conn, message); err != nil {
			stopKeepalive()
			conn.CloseNow()
		}
	})
	defer screen.Close()
	// 端末は接続時に登録し、音声はマイクを取れてofferが届いた時だけ利用可能にする。
	if c.displays != nil {
		key, name := display.RequestIdentity(r)
		c.displays.Register(connID, key, name)
		defer c.displays.Leave(connID)
	}
	sameOrigin := screenupdates.AcceptsResourceOrigin(r)
	if c.capture != nil && (sameOrigin || display.IsChromeExtensionOrigin(r.Header.Get("Origin"))) {
		conn.SetReadLimit(screencapture.ReadLimit)
		send := func(ctx context.Context, message map[string]any) bool { return c.writeMessage(ctx, message, connID) }
		if sameOrigin && screencapture.Safari(r.UserAgent()) {
			c.capture.JoinFeature(connID, display.Screen, send)
		}
		// カメラはSafariに限定しない。ブラウザで許可された映像のみ受け付ける。
		c.capture.JoinFeature(connID, display.Camera, send)
		defer c.capture.Leave(connID)
	}
	joined := false
	if c.displays != nil {
		ctx, cancel := context.WithCancel(r.Context())
		done := make(chan struct{})
		changed, unsubscribe := c.displays.Subscribe()
		go func() {
			defer close(done)
			c.sendDisplays(ctx, connID, changed)
		}()
		// 一覧を送る処理を止めて購読を解いてから、端末を外す。
		defer func() {
			cancel()
			<-done
			unsubscribe()
		}()
	}
	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			// タブを閉じたとき（StatusGoingAway）も、正常な切断として扱う。
			if status := websocket.CloseStatus(err); status != websocket.StatusNormalClosure && status != websocket.StatusGoingAway {
				log.Printf("wschat read error: %v", err)
			}
			return
		}
		var msg struct {
			Type       string                 `json:"type"`
			SDP        string                 `json:"sdp"`
			Candidate  *types.RTCIceCandidate `json:"candidate"`
			Name       string                 `json:"name"`
			Feature    display.Feature        `json:"feature"`
			DeviceID   string                 `json:"device_id"`
			Manual     bool                   `json:"manual"`
			PlaybackID string                 `json:"playback_id"`
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			log.Printf("wschat client message parse error: %v", err)
			continue
		}
		if c.capture != nil && c.capture.Handle(r.Context(), connID, msg.Type, data) {
			continue
		}
		if screen.Handle(msg.Type, data) {
			continue
		}
		if msg.Type == "playback_ack" {
			if ack, ok := c.acknowledgePlayback(connID, msg.PlaybackID); ok {
				select {
				case c.downstream <- ack:
				case <-r.Context().Done():
					return
				case <-c.ctx.Done():
					return
				}
			}
			continue
		}
		if msg.Type == "webrtc.offer" || msg.Type == "webrtc.close" {
			c.clearPlayback(connID)
		}
		if msg.Type == "webrtc.close" && c.displays != nil && joined {
			c.displays.SetAvailable(connID, display.Voice, false)
			joined = false
		}
		if msg.Type == "webrtc.offer" && c.displays != nil && !joined {
			c.displays.SetAvailable(connID, display.Voice, true)
			joined = true
		}
		if strings.HasPrefix(msg.Type, "webrtc.") {
			sig := types.RTCSignal{
				Type:      msg.Type,
				SDP:       msg.SDP,
				Candidate: msg.Candidate,
				ClientID:  connID,
			}
			select {
			case c.downstream <- types.EventRTCSignal{RTCSignal: sig}:
			case <-r.Context().Done():
				return
			case <-c.ctx.Done():
				return
			}
			continue
		}
		if c.displays == nil {
			continue
		}
		switch msg.Type {
		case "identify_device":
			if key := display.Key(msg.DeviceID); key != "" {
				c.displays.Identify(connID, key)
				// ページ側の保存済み名称は、拡張が先に接続していても引き継ぐ。
				if name := strings.TrimSpace(msg.Name); name != "" {
					c.displays.Rename(connID, name)
				}
			}
		case "select_device":
			if err := c.displays.SelectFeature(msg.Feature, msg.DeviceID); err != nil {
				log.Printf("wschat: 機能の端末を選べません: %v", err)
				c.writeMessage(r.Context(), map[string]any{"type": "device_selection_error", "error": err.Error(), "device_routes": c.displays.Routes(connID)}, connID)
			} else if msg.Feature == display.Voice {
				name := "自動"
				for _, d := range c.displays.Routes(connID).Devices {
					if d.ID == msg.DeviceID {
						name = d.Name
						break
					}
				}
				c.operations.Record(r.Context(), "会話端末の変更", fmt.Sprintf("会話端末を%qに切り替えた。", name))
			}
		case "set_display_name":
			// 名前は接続中の全機能に適用され、cookieにも保存される。
			c.displays.Rename(connID, displayName(r, msg.Name))
		case "select_display":
			// 旧拡張の接続直後の自動要求は、サーバー側の自動選択で代替する。
			if !msg.Manual {
				continue
			}
			// 画面は一覧から選ぶので、選べないのは一覧を送る前後に端末が切断したときだけ。
			if err := c.displays.Select(msg.Name); err != nil {
				log.Printf("wschat: 端末を選べません: %v", err)
			} else {
				c.operations.Record(r.Context(), "会話端末の変更", fmt.Sprintf("会話端末を%qに切り替えた。", msg.Name))
			}
		}
	}
}

// sendDisplays は、接続した直後と、端末の一覧や選択が変わるたびに、その接続へ一覧を送る。
// マイクを取れずに一覧に載っていない端末にも送り、ほかの端末を選べるようにする。
func (c *chatWS) sendDisplays(ctx context.Context, connID string, changed <-chan struct{}) {
	for {
		displays := []map[string]any{}
		for _, d := range c.displays.Snapshot() {
			displays = append(displays, map[string]any{"name": d.Name, "active": d.Active, "self": d.ConnID == connID})
		}
		c.writeMessage(ctx, map[string]any{"type": "displays", "displays": displays, "device_routes": c.displays.Routes(connID)}, connID)
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}

// displayName は、登録された名前を整える。登録されていなければ User-Agent から作る。
func displayName(r *http.Request, name string) string {
	if name = strings.TrimSpace(name); name != "" {
		return name
	}
	return display.NameFromUserAgent(r.UserAgent())
}

func (c *chatWS) close() error {
	var err error
	c.once.Do(func() {
		if c.cancel != nil {
			c.cancel()
		}
		c.closerWG.Wait()
		close(c.upstream)
		close(c.downstream)
		if c.holder != nil {
			c.holder.clearAll()
		}
	})
	return err
}

// pendingPlayback は、送信したマーカーに対して1回だけ、送信先の接続からの確認を受け付ける。
type pendingPlayback struct {
	marker types.EventPlaybackMarker
	id     string
	until  time.Time
}

func (c *chatWS) sendPlaybackMarker(ctx context.Context, marker types.EventPlaybackMarker) {
	if !c.playbackSelection(marker.PeerID, marker.SelectionRevision) {
		return
	}
	p := pendingPlayback{marker: marker, id: uuid.NewString(), until: time.Now().Add(10 * time.Second)}
	c.playbackMu.Lock()
	c.playback = p
	c.playbackMu.Unlock()
	c.writeMessage(ctx, map[string]any{"type": "playback_marker", "playback_id": p.id, "generation_id": marker.GenerationID,
		"ssrc": marker.SSRC, "rtp_timestamp": marker.Timestamp}, marker.PeerID)
}

func (c *chatWS) clearPlayback(peerID string) {
	c.playbackMu.Lock()
	defer c.playbackMu.Unlock()
	if c.playback.marker.PeerID == peerID {
		c.playback = pendingPlayback{}
	}
}

func (c *chatWS) acknowledgePlayback(peerID, id string) (types.EventPlaybackAcknowledged, bool) {
	c.playbackMu.Lock()
	defer c.playbackMu.Unlock()
	p := c.playback
	if !c.playbackSelection(peerID, p.marker.SelectionRevision) || p.marker.PeerID != peerID || id == "" || p.id != id || time.Now().After(p.until) {
		return types.EventPlaybackAcknowledged{}, false
	}
	c.playback = pendingPlayback{}
	return types.EventPlaybackAcknowledged{ReplyID: p.marker.ReplyID, PeerID: peerID, SelectionRevision: p.marker.SelectionRevision, GenerationID: p.marker.GenerationID}, true
}

func (c *chatWS) playbackSelection(id string, rev uint64) bool {
	if c.displays == nil {
		return false
	}
	currentID, currentRev := c.displays.ActiveSelection()
	return id == currentID && rev == currentRev
}
