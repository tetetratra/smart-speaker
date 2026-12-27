// Package localverify は外部APIを呼ばずに会話経路を検証するための偽サービス。
package localverify

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"nhooyr.io/websocket"
	"strings"
	"sync"
	"time"
)

type Backend struct {
	ctx           context.Context
	mu            sync.Mutex
	conn          *websocket.Conn
	count         int
	voiceRequests int
	text, user    string
}

// whiteboardPrefix で始まる発話は、会話AIが頭脳AIに任せ、頭脳AIがツール（set_whiteboard）を呼ぶ。
const whiteboardPrefix = "ホワイトボード:"

// backchannelPrefix で始まる発話は、相槌として会話AIが返答や委譲をしない。
// 読み上げが止まって再開するのを確かめられるよう、会話AIの応答は backchannelDelay だけ遅らせて返す。
const (
	backchannelPrefix = "相槌:"
	backchannelDelay  = 2 * time.Second
)

func New(ctx context.Context) (*Backend, http.Handler) {
	b := &Backend{ctx: ctx}
	mux := http.NewServeMux()
	mux.HandleFunc("/realtime", b.realtime)
	mux.HandleFunc("/responses", b.responses)
	mux.HandleFunc("/decisions", b.decisions)
	// TTSのアダプタの代わり。どの文でも同じ合成音のWAVを返す。
	mux.HandleFunc("/tts", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(toneWAV())
	})
	mux.HandleFunc("/debug/utterance", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(405)
			return
		}
		var input struct{ Text string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil || strings.TrimSpace(input.Text) == "" {
			http.Error(w, "textが必要", 400)
			return
		}
		if err := b.Say(input.Text); err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		w.WriteHeader(204)
	})
	return b, mux
}

// VoiceRequests は検証中にRealtimeへ頼んだ応答の回数。
func (b *Backend) VoiceRequests() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.voiceRequests
}

func (b *Backend) Say(text string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == nil {
		return fmt.Errorf("Realtime接続がまだありません")
	}
	b.count++
	b.text = text
	b.user = fmt.Sprintf("user%d", b.count)
	for _, event := range []any{
		map[string]any{"type": "input_audio_buffer.speech_started", "item_id": b.user},
		map[string]any{"type": "input_audio_buffer.speech_stopped", "item_id": b.user},
		map[string]any{"type": "input_audio_buffer.committed", "item_id": b.user},
		map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": b.user, "transcript": text, "usage": map[string]any{"type": "duration", "seconds": 2}},
	} {
		if err := b.send(event); err != nil {
			return err
		}
	}
	return nil
}

// RealtimeEvents は偽Realtime APIから、遅延・失敗・重複を含むイベント列を
// 指定された順に送る。外部APIを使わず長い発話の通知順を再現する。
func (b *Backend) RealtimeEvents(events ...map[string]any) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == nil {
		return fmt.Errorf("Realtime接続がまだありません")
	}
	for _, event := range events {
		if err := b.send(event); err != nil {
			return err
		}
	}
	return nil
}

func (b *Backend) send(v any) error {
	ctx, cancel := context.WithTimeout(b.ctx, 3*time.Second)
	defer cancel()
	raw, _ := json.Marshal(v)
	return b.conn.Write(ctx, websocket.MessageText, raw)
}
func (b *Backend) realtime(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.Close(websocket.StatusNormalClosure, "")
	// ツールの一覧を含むセッション設定は既定の上限（32KiB）を超えるので、本物の API と同じく大きめに受け付ける。
	c.SetReadLimit(1 << 20)
	b.mu.Lock()
	b.conn = c
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.conn == c {
			b.conn = nil
		}
		b.mu.Unlock()
	}()
	for {
		_, raw, err := c.Read(b.ctx)
		if err != nil {
			return
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			return
		}
		b.mu.Lock()
		if b.conn != c {
			b.mu.Unlock()
			return
		}
		switch m["type"] {
		case "session.update":
			b.send(map[string]any{"type": "session.updated"})
		case "input_audio_buffer.clear":
			b.send(map[string]any{"type": "input_audio_buffer.cleared"})
		case "conversation.item.delete":
			b.send(map[string]any{"type": "conversation.item.deleted", "item_id": m["item_id"]})
		case "conversation.item.create":
			b.send(map[string]any{"type": "conversation.item.added", "item": m["item"], "previous_item_id": m["previous_item_id"]})

		}
		b.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// responses は頭脳AI（Responses API）の代わり。ホワイトボードの依頼なら set_whiteboard を呼び、結果が届いたら話す内容を返す。
func (b *Backend) decisions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input     []struct{ Content []struct{ Text string } }
		Questions []struct{ Choices []struct{ Value string } }
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "不正な判断依頼", 400)
		return
	}
	if len(req.Input) != 1 || len(req.Input[0].Content) != 1 {
		http.Error(w, "不正な判断依頼", 400)
		return
	}
	_, text, _ := strings.Cut(req.Input[0].Content[0].Text, "\nuser: ")
	route, phrase := "respond", "respond__hello"
	if strings.HasPrefix(text, whiteboardPrefix) {
		route, phrase = "medium", "delegate__check_request"
	} else if text == "さっき送った画像について詳しく教えて" {
		route, phrase = "medium", "delegate__image_request"
	}
	first := len(req.Questions) == 1 && len(req.Questions[0].Choices) == 5
	if first {
		b.mu.Lock()
		b.voiceRequests++
		b.mu.Unlock()
	}
	if first && strings.HasPrefix(text, backchannelPrefix) {
		route = "ignore"
		select {
		case <-time.After(backchannelDelay):
		case <-r.Context().Done():
			return
		}
	}
	if !first {
		// 実APIと同様、今回提示された定型文の中からだけ選ぶ。
		if len(req.Questions) != 1 || len(req.Questions[0].Choices) == 0 {
			http.Error(w, "定型文の選択肢がありません", 400)
			return
		}
		route = req.Questions[0].Choices[0].Value
		for _, choice := range req.Questions[0].Choices {
			if choice.Value == phrase {
				route = phrase
				break
			}
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": route}}, "usage": map[string]any{"input_tokens": 1400, "output_tokens": 0, "input_tokens_details": map[string]any{"cached_tokens": 0, "cache_write_tokens": 0}}})
}

func (b *Backend) responses(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Input json.RawMessage
		Text  struct{ Format struct{ Name string } }
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 40<<20)).Decode(&payload) != nil {
		http.Error(w, "invalid", 400)
		return
	}
	if payload.Text.Format.Name == "phrases" {
		var original string
		if json.Unmarshal(payload.Input, &original) != nil {
			http.Error(w, "invalid phrases", 400)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"status": "completed", "output": []any{map[string]any{"content": []any{map[string]any{"type": "output_text", "text": original}}}}})
		return
	}
	var input []map[string]any
	if json.Unmarshal(payload.Input, &input) != nil || len(input) == 0 {
		http.Error(w, "invalid input", 400)
		return
	}
	prompt, _ := input[0]["content"].(string)
	images := 0
	if parts, ok := input[0]["content"].([]any); ok {
		var text strings.Builder
		for _, raw := range parts {
			if part, ok := raw.(map[string]any); ok {
				if value, ok := part["text"].(string); ok {
					text.WriteString(value)
				}
				if part["type"] == "input_image" {
					images++
				}
			}
		}
		prompt = text.String()
	}
	content := ""
	if i := strings.LastIndex(prompt, whiteboardPrefix); i >= 0 {
		content, _, _ = strings.Cut(prompt[i+len(whiteboardPrefix):], "\n")
		content = strings.TrimSpace(content)
	}
	reply, _ := json.Marshal(map[string]any{"recipient": nil, "text": "ホワイトボードに書いたよ。", "reference": "会話AIだけが参照する補足です。", "no_reply": false, "follow_up_on_silence": false})
	output := []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(reply)}}}}
	if images > 0 {
		reply, _ := json.Marshal(map[string]any{"recipient": nil, "text": fmt.Sprintf("画像%d枚を受け取りました。これはローカル確認用の応答です。", images), "reference": "", "no_reply": false, "follow_up_on_silence": false})
		output = []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(reply)}}}}
	} else if input[len(input)-1]["type"] != "function_call_output" {
		arguments, _ := json.Marshal(map[string]string{"content": content})
		output = []any{map[string]any{"type": "function_call", "call_id": fmt.Sprintf("call_%d", time.Now().UnixNano()), "name": "set_whiteboard", "arguments": string(arguments)}}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("fixture_resp_%d", time.Now().UnixNano()), "status": "completed", "usage": map[string]any{"input_tokens": 12080, "output_tokens": 160, "input_tokens_details": map[string]any{"cached_tokens": 10420, "cache_write_tokens": 0}}, "output": output})
}

func toneWAV() []byte {
	// 一文につき約1秒の合成音。実際の音声合成の品質はこの検証の対象外。
	pcm := make([]byte, 48000)
	for i := 0; i < len(pcm)/2; i++ {
		sample := int16(math.Sin(float64(i)*2*math.Pi*440/24000) * 1500)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(sample))
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	binary.Write(&out, binary.LittleEndian, uint32(len(pcm)+36))
	out.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(24000), uint32(48000), uint16(2), uint16(16)} {
		binary.Write(&out, binary.LittleEndian, v)
	}
	out.WriteString("data")
	binary.Write(&out, binary.LittleEndian, uint32(len(pcm)))
	out.Write(pcm)
	return out.Bytes()
}
