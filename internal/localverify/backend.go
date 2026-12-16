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
	ctx        context.Context
	mu         sync.Mutex
	conn       *websocket.Conn
	count      int
	apiError   string
	text, user string
	// notice は、直前に Realtime の会話へ足された system の知らせ（頭脳AIの話す内容など）。
	notice string
}

// whiteboardPrefix で始まる発話は、振り分けで頭脳AIに任せ、頭脳AIがツール（set_whiteboard）を呼ぶ。
const whiteboardPrefix = "ホワイトボード:"

// backchannelPrefix で始まる発話は、相槌として振り分けで応答しない（ignore）と判定する。
// 読み上げが止まって再開するのを確かめられるよう、判定は backchannelDelay だけ遅らせて返す。
const (
	backchannelPrefix = "相槌:"
	backchannelDelay  = 2 * time.Second
)

func New(ctx context.Context) (*Backend, http.Handler) {
	b := &Backend{ctx: ctx}
	mux := http.NewServeMux()
	mux.HandleFunc("/realtime", b.realtime)
	mux.HandleFunc("/decisions", b.decisions)
	mux.HandleFunc("/responses", b.responses)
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
	mux.HandleFunc("POST /debug/api-error", func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Message string }
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
			http.Error(w, "messageが必要", 400)
			return
		}
		b.mu.Lock()
		defer b.mu.Unlock()
		b.apiError = input.Message
		if b.apiError != "" && b.conn != nil {
			if err := b.send(map[string]any{"type": "error", "error": map[string]string{"message": b.apiError}}); err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
		}
		w.WriteHeader(204)
	})
	return b, mux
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
	} {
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
	if b.rejectAPIError(w) {
		return
	}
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
			if item, _ := m["item"].(map[string]any); item["role"] == "system" {
				content, _ := item["content"].([]any)
				if len(content) > 0 {
					b.notice, _ = content[0].(map[string]any)["text"].(string)
				}
			}
			b.send(map[string]any{"type": "conversation.item.added", "item": m["item"], "previous_item_id": m["previous_item_id"]})
		case "response.create":
			// 会話の外の応答のうち、書き起こしには話したことにした文をそのまま返す。
			// 応答の候補には、そのまま返す場合の応答と、頭脳AIに任せる場合の一次応答を返す。
			if response := m["response"].(map[string]any); response["conversation"] == "none" {
				metadata, _ := response["metadata"].(map[string]any)
				id, text := "transcript/"+b.user, b.text
				switch metadata["candidate_kind"] {
				case "respond":
					id, text = "candidate-respond/"+b.user, "確認しました。\n"+b.text+"。続けて話してください。"
				case "first":
					id, text = "candidate-first/"+b.user, "ちょっと見てみるね。"
				}
				for _, event := range []any{
					map[string]any{"type": "response.created", "response": map[string]any{"id": id, "metadata": response["metadata"]}},
					map[string]any{"type": "response.done", "response": map[string]any{"id": id, "status": "completed", "metadata": response["metadata"],
						"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": text}}}}}},
				} {
					if err = b.send(event); err != nil {
						break
					}
				}
				break
			}
			responseID, itemID := fmt.Sprintf("response%d", b.count), fmt.Sprintf("assistant%d", b.count)
			metadata := m["response"].(map[string]any)["metadata"]
			text := "確認しました。\n" + b.text + "。続けて話してください。"
			// 頭脳AIの話す内容が届いていれば、それを伝える。
			if _, answer, ok := strings.Cut(b.notice, brainAnswerPrefix); ok {
				answer, _, _ = strings.Cut(answer, "\n")
				text = answer + "。"
			}
			events := []any{
				map[string]any{"type": "response.created", "response": map[string]any{"id": responseID, "metadata": metadata}},
				map[string]any{"type": "conversation.item.added", "previous_item_id": b.user, "item": map[string]any{"id": itemID}},
				map[string]any{"type": "response.output_text.delta", "response_id": responseID, "item_id": itemID, "delta": text},
				map[string]any{"type": "response.output_text.done", "response_id": responseID, "item_id": itemID, "text": text},
				map[string]any{"type": "response.done", "response": map[string]any{"id": responseID, "status": "completed"}},
			}
			for _, event := range events {
				if err = b.send(event); err != nil {
					break
				}
			}
		}
		b.mu.Unlock()
		if err != nil {
			return
		}
	}
}

// brainAnswerPrefix は、偽の頭脳AIが返す話す内容の書き出し。
const brainAnswerPrefix = "頭脳AIの答え: "

// decisions は Decisions API の代わり。ホワイトボードの依頼は頭脳AIに任せ、相槌は応答しない。それ以外は Realtime がそのまま返す。
func (b *Backend) decisions(w http.ResponseWriter, r *http.Request) {
	var payload struct {
		Input []struct {
			Content []struct{ Text string }
		}
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&payload) != nil || len(payload.Input) == 0 {
		http.Error(w, "invalid", 400)
		return
	}
	var input strings.Builder
	for _, part := range payload.Input[0].Content {
		input.WriteString(part.Text)
	}
	// 履歴のいちばん新しいユーザーの行（「[日時] user: 本文」）が今回の発話。
	last := ""
	for _, line := range strings.Split(input.String(), "\n") {
		if _, text, ok := strings.Cut(line, "] user: "); ok {
			last = text
		}
	}
	choice := "respond"
	switch {
	case strings.HasPrefix(last, whiteboardPrefix):
		choice = "delegate"
	case strings.HasPrefix(last, backchannelPrefix):
		choice = "ignore"
		select {
		case <-time.After(backchannelDelay):
		case <-r.Context().Done():
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"answers": []any{map[string]any{"type": "choice", "name": "turn", "choice": choice, "confidence": 1}}})
}

// responses は頭脳AI（Responses API）の代わり。ホワイトボードの依頼なら set_whiteboard を呼び、結果が届いたら話す内容を返す。
func (b *Backend) responses(w http.ResponseWriter, r *http.Request) {
	if b.rejectAPIError(w) {
		return
	}
	var payload struct{ Input []map[string]any }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 40<<20)).Decode(&payload) != nil || len(payload.Input) == 0 {
		http.Error(w, "invalid", 400)
		return
	}
	prompt, _ := payload.Input[0]["content"].(string)
	images := 0
	if parts, ok := payload.Input[0]["content"].([]any); ok {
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
	reply, _ := json.Marshal(map[string]any{"recipient": nil, "text": brainAnswerPrefix + "ホワイトボードに書いたよ"})
	output := []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(reply)}}}}
	if images > 0 {
		reply, _ := json.Marshal(map[string]any{"recipient": nil, "text": fmt.Sprintf("画像%d枚を受け取りました。これはローカル確認用の応答です。", images)})
		output = []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(reply)}}}}
	} else if payload.Input[len(payload.Input)-1]["type"] != "function_call_output" {
		arguments, _ := json.Marshal(map[string]string{"content": content})
		output = []any{map[string]any{"type": "function_call", "call_id": fmt.Sprintf("call_%d", time.Now().UnixNano()), "name": "set_whiteboard", "arguments": string(arguments)}}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"output": output})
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

// rejectAPIError は画面の通常の送信経路でエラー表示と復帰を確認するための偽API。
func (b *Backend) rejectAPIError(w http.ResponseWriter) bool {
	b.mu.Lock()
	message := b.apiError
	b.mu.Unlock()
	if message == "" {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusInternalServerError)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": message}})
	return true
}
