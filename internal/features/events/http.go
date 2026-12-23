package events

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/types"
)

const ExternalSource = "external_event"
const ExternalSourceDescription = "外部HTTPから受け取ったイベント。event.metadata.name にイベント名、event.metadata.payload に任意のJSON値が入ります。"
const maxEventRequestBytes = 256 * 1024

// ExternalInput は外部から受け取るイベントの形式。
type ExternalInput struct {
	Name    string          `json:"name"`
	Payload json.RawMessage `json:"payload"`
}

// RegisterHTTP は外部からのイベントを受け付ける。会話への記録と購読は既存のGatewayに任せる。
func RegisterHTTP(mux *http.ServeMux, deliver func(context.Context, types.ConversationInput) error) {
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if deliver == nil {
			http.Error(w, "イベント発行機能を利用できません", http.StatusServiceUnavailable)
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxEventRequestBytes))
		decoder.DisallowUnknownFields()
		var input ExternalInput
		err := decoder.Decode(&input)
		if err == nil {
			if trailing := decoder.Decode(new(any)); trailing != io.EOF {
				err = trailing
				if err == nil {
					err = errors.New("複数のJSON値は指定できません")
				}
			}
		}
		if err != nil {
			var sizeErr *http.MaxBytesError
			if errors.As(err, &sizeErr) {
				http.Error(w, "本文は256KiB以内で指定してください", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "nameとpayloadを持つJSONを指定してください", http.StatusBadRequest)
			}
			return
		}
		if strings.TrimSpace(input.Name) == "" || input.Payload == nil {
			http.Error(w, "空でないnameとpayloadを指定してください", http.StatusBadRequest)
			return
		}
		input.Name = strings.TrimSpace(input.Name)
		text, err := json.Marshal(input)
		if err != nil {
			http.Error(w, "イベントを組み立てられませんでした", http.StatusBadRequest)
			return
		}
		// イベントのペイロードは後から既存履歴で取得するため、過去になっても本文を残す。
		if err := publish(r.Context(), deliver, ExternalSource, input.Name, string(text), map[string]any{"name": input.Name, "payload": input.Payload}, types.ConversationFlags{UserAlreadyKnows: true, Subscribable: true}); err != nil {
			http.Error(w, "イベントを受け付けられませんでした", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("{\"accepted\":true}\n"))
	})
}
