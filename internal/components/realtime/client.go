package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/openaiapi"
	"io"
	"net/http"
	"net/url"
	"nhooyr.io/websocket"
	"time"
)

// transport は一接続の送受信。送信待ちは受信側や呼び出し元へ伝えない。
type transport struct {
	conn       *websocket.Conn
	commands   *eventqueue.Queue[any]
	cancel     context.CancelFunc
	epoch      uint64
	usage      *aiusage.Store
	usageModel string
}
type incoming struct {
	epoch uint64
	data  []byte
	conn  *transport
	err   error
	event any
}

func dial(ctx context.Context, cfg Config, epoch uint64) (*transport, error) {
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = "wss://api.openai.com/v1/realtime"
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("model", cfg.Model)
	u.RawQuery = q.Encode()
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn, resp, err := websocket.Dial(dialCtx, u.String(), &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": []string{"Bearer " + cfg.APIKey}}})
	if err != nil {
		if resp != nil && resp.StatusCode >= 300 {
			body, _ := io.ReadAll(resp.Body)
			return nil, openaiapi.ResponseError(resp.Status, body)
		}
		return nil, fmt.Errorf("Realtime接続: %w", err)
	}
	conn.SetReadLimit(16 << 20)
	return &transport{conn: conn, commands: eventqueue.New[any](nil), epoch: epoch, usage: cfg.Usage, usageModel: cfg.Model}, nil
}
func (t *transport) run(parent context.Context, events *eventqueue.Queue[incoming]) {
	ctx, cancel := context.WithCancel(parent)
	t.cancel = cancel
	go func() {
		defer cancel()
		for {
			v, ok := t.commands.Pop(ctx)
			if !ok {
				return
			}
			data, err := json.Marshal(v)
			if err != nil {
				events.Push(incoming{epoch: t.epoch, err: err})
				return
			}
			writeCtx, done := context.WithTimeout(ctx, 10*time.Second)
			var id string
			if t.usage != nil {
				id = t.observeWrite(v)
			}
			err = t.conn.Write(writeCtx, websocket.MessageText, data)
			if err != nil && id != "" {
				t.usage.Finish(aiusage.Call{ID: id, Status: "send_error", Class: aiusage.Mixed})
			}
			done()
			if err != nil {
				events.Push(incoming{epoch: t.epoch, err: err})
				return
			}
		}
	}()
	go func() {
		defer cancel()
		for {
			_, data, err := t.conn.Read(ctx)
			if err != nil {
				events.Push(incoming{epoch: t.epoch, err: err})
				return
			}
			events.Push(incoming{epoch: t.epoch, data: data})
		}
	}()
}
func (t *transport) send(v any) { t.commands.Push(v) }
func (t *transport) close() {
	if t.cancel != nil {
		t.cancel()
	}
	if t.conn != nil {
		// ピアの終了フレームを待つ間も、イベントループは次の再試行を管理する。
		go t.conn.Close(websocket.StatusNormalClosure, "")
	}
}

func sessionUpdate(cfg Config, instructions string) map[string]any {
	// 話し始めても既存の読み上げを破棄しない。相槌なら、音声応答の結果を受けて止めた位置から続ける。
	turnDetection := map[string]any{"type": cfg.TurnDetection, "create_response": false, "interrupt_response": false}
	if cfg.TurnDetection == "server_vad" {
		turnDetection["silence_duration_ms"] = 800
	} else {
		turnDetection["eagerness"] = "auto"
	}
	return map[string]any{"type": "session.update", "session": map[string]any{
		"type": "realtime", "output_modalities": []string{"text"}, "instructions": instructions,
		"audio": map[string]any{"input": map[string]any{
			"format":          map[string]any{"type": "audio/pcm", "rate": 24000},
			"noise_reduction": map[string]any{"type": cfg.NoiseReduction},
			"turn_detection":  turnDetection,
		}},
	}}
}

// observeWrite は、送信に進んだ生成の試行だけを計測する。
func (t *transport) observeWrite(v any) string {
	cmd, _ := v.(map[string]any)
	if cmd["type"] != "response.create" {
		return ""
	}
	res, _ := cmd["response"].(map[string]any)
	meta, _ := res["metadata"].(map[string]string)
	id := meta["voice_request"]
	if id == "" {
		return ""
	}
	t.usage.Start(aiusage.Call{ID: id, Origin: fmt.Sprintf("%d/%s", t.epoch, meta["voice_item"]), AI: aiusage.Realtime, Model: t.usageModel, Purpose: "voice", Status: "pending", Class: aiusage.Mixed})
	return id
}
