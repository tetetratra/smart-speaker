package wschat

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"nhooyr.io/websocket"

	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	types "github.com/tetetratra/smart-speaker/internal/types"
)

// NewStage registers /ws/chat on the provided mux and returns a stage that
// pushes graph events to the connected client, and receives WebRTC signaling
// messages from the client.
// displays には接続した端末を登録し、端末の一覧と選択の変更を各接続へ送る。nil なら端末を扱わない。
// チャット画面からの入力と停止も受け取り、会話の記録と頭脳AIへ流す。history は、チャット画面を開いたときに送る会話履歴。
func NewStage(mux *http.ServeMux, displays *display.Store, history *conversationhistory.Store) *graph.Stage {
	holder := &connHolder{}
	c := &chatWS{
		upstream:   make(chan types.Event),
		downstream: make(chan types.Event),
		holder:     holder,
		displays:   displays,
		history:    history,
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
}

func (h *connHolder) add(id string, c *websocket.Conn) {
	h.mu.Lock()
	if h.conns == nil {
		h.conns = map[string]*websocket.Conn{}
	}
	h.conns[id] = c
	h.mu.Unlock()
}

func (h *connHolder) remove(id string) {
	h.mu.Lock()
	if h.conns != nil {
		if conn, ok := h.conns[id]; ok {
			conn.Close(websocket.StatusNormalClosure, "bye")
			delete(h.conns, id)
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
			conn.Close(websocket.StatusNormalClosure, "bye")
			delete(h.conns, id)
		}
	}
	h.mu.Unlock()
}

type chatWS struct {
	node       *graph.Stage
	upstream   chan types.Event
	downstream chan types.Event
	holder     *connHolder
	displays   *display.Store
	history    *conversationhistory.Store
	once       sync.Once
	ctx        context.Context
	cancel     context.CancelFunc
	closerWG   sync.WaitGroup
	nextConnID uint64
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
	case types.EventConversationRecordAdded:
		record := ev.ConversationRecord
		msg = map[string]any{"type": "conversation_records", "records": []map[string]any{recordMessage(record)}}
	default:
		return nil, "", false
	}
	return msg, targetID, true
}

func recordMessage(record types.ConversationRecord) map[string]any {
	return map[string]any{
		"id":            record.ID,
		"role":          record.Role,
		"generation_id": uint64(record.GenerationID),
		"text":          record.Text,
		"source":        record.Source,
		"title":         record.Title,
		"call_id":       record.CallID,
		"arguments":     record.Arguments,
		"output":        record.Output,
		"error":         record.Error,
		"created_at":    record.CreatedAt,
	}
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
		} else {
			conn.Close(websocket.StatusNormalClosure, "")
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
	connID := fmt.Sprintf("ws-%d", atomic.AddUint64(&c.nextConnID, 1))
	if c.holder != nil {
		c.holder.add(connID, conn)
	}
	defer func() {
		if c.holder != nil {
			c.holder.remove(connID)
		}
	}()
	// joined は、この接続を端末として一覧に載せたか。マイクを取れて offer が届いてから載せる。
	// 接続しただけで載せると、マイクを取れない端末や許可を待っている端末が「最後に接続した端末」として会話を受け持ち、無音になるため。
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
			if joined {
				c.displays.Leave(connID)
			}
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
			Type      string                 `json:"type"`
			SDP       string                 `json:"sdp"`
			Candidate *types.RTCIceCandidate `json:"candidate"`
			Name      string                 `json:"name"`
			Text      string                 `json:"text"`
		}
		if err := json.Unmarshal(data, &msg); err != nil {
			log.Printf("wschat client message parse error: %v", err)
			continue
		}
		if msg.Type == "webrtc.offer" && c.displays != nil && !joined {
			c.displays.Join(connID, displayName(r, cookieDisplayName(r)))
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
		switch msg.Type {
		case "chat_input":
			c.chatInput(r.Context(), msg.Text)
			continue
		case "chat_stop":
			c.send(r.Context(), types.EventBrainCancel{})
			continue
		case "load_history":
			c.sendHistory(r.Context(), connID)
			continue
		}
		if c.displays == nil {
			continue
		}
		switch msg.Type {
		case "set_display_name":
			// 一覧に載る前なら Rename は何もしない。名前は cookie に保存され、offer が届いたときに使われる。
			c.displays.Rename(connID, displayName(r, msg.Name))
		case "select_display":
			// 画面は一覧から選ぶので、選べないのは一覧を送る前後に端末が切断したときだけ。
			if err := c.displays.Select(msg.Name); err != nil {
				log.Printf("wschat: 端末を選べません: %v", err)
			}
		}
	}
}

// send は、画面から受けた操作をグラフへ流す。接続かステージが閉じたら諦める。
func (c *chatWS) send(ctx context.Context, e types.Event) {
	select {
	case c.downstream <- e:
	case <-ctx.Done():
	case <-c.ctx.Done():
	}
}

// chatInput は、チャット画面で入力された文を、ユーザーの入力の記録として会話に入れる。頭脳AIへの依頼は、記録を受けた会話の流れが出す。
// Realtime を通さないので、モデルはもう知っている（ModelAlreadyKnows）ものとして記録係に保存させる。
// 相手に向けた入力なので、会話の時計も進める（チャットの途中で古い会話がメモリ化されないように）。
func (c *chatWS) chatInput(ctx context.Context, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	record := types.ConversationRecord{ID: "chat/" + uuid.NewString(), Role: types.RoleUser, Text: text, Source: types.ChatSource, CreatedAt: time.Now()}
	c.send(ctx, types.EventConversationInput{ConversationInput: types.ConversationInput{Record: record, ModelAlreadyKnows: true}})
	c.send(ctx, types.EventConversationActive{})
}

// sendHistory は、会話履歴をすべて、頼んだ接続にだけ送る。チャット画面を開いたときに、これまでのやりとりを並べるのに使う。
// メイン画面には送らない。古い navigate_screen の記録で画面が切り替わったりしないように、届いた記録の差分（conversation_records）とは種類を分ける。
func (c *chatWS) sendHistory(ctx context.Context, connID string) {
	records := []map[string]any{}
	if c.history != nil {
		for _, record := range c.history.Snapshot() {
			records = append(records, recordMessage(record))
		}
	}
	c.writeMessage(ctx, map[string]any{"type": "conversation_history", "records": records}, connID)
}

// sendDisplays は、接続した直後と、端末の一覧や選択が変わるたびに、その接続へ一覧を送る。
// マイクを取れずに一覧に載っていない端末にも送り、ほかの端末を選べるようにする。
func (c *chatWS) sendDisplays(ctx context.Context, connID string, changed <-chan struct{}) {
	for {
		displays := []map[string]any{}
		for _, d := range c.displays.Snapshot() {
			displays = append(displays, map[string]any{"name": d.Name, "active": d.Active, "self": d.ConnID == connID})
		}
		c.writeMessage(ctx, map[string]any{"type": "displays", "displays": displays}, connID)
		select {
		case <-ctx.Done():
			return
		case <-changed:
		}
	}
}

// displayNameCookie は、端末の画面で登録した名前を保存する cookie。WebSocket の接続時に送られてくる。
const displayNameCookie = "display_name"

func cookieDisplayName(r *http.Request) string {
	cookie, err := r.Cookie(displayNameCookie)
	if err != nil {
		return ""
	}
	name, err := url.PathUnescape(cookie.Value)
	if err != nil {
		return ""
	}
	return name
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
