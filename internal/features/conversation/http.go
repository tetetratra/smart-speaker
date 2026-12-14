package conversation

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"
)

func RegisterHTTP(mux *http.ServeMux, service *Service) {
	mux.HandleFunc("/api/conversation/user", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		var input struct {
			Text string `json:"text"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024))
		if err := decoder.Decode(&input); err != nil {
			http.Error(w, "textを持つJSONを指定してください", http.StatusBadRequest)
			return
		}
		if decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "JSONは1件だけ指定してください", http.StatusBadRequest)
			return
		}
		accepted, err := service.SubmitUser(r.Context(), input.Text)
		if errors.Is(err, ErrEmptyText) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err != nil {
			log.Printf("conversation: 文字入力の受付に失敗しました: %v", err)
			http.Error(w, "文字入力を受け付けられませんでした", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"accepted_at": accepted})
	})
	mux.HandleFunc("/api/conversation/guide", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			methodNotAllowed(w, "GET")
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, guide)
	})
	mux.HandleFunc("/api/conversation", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		switch r.Method {
		case http.MethodPost:
			var input struct {
				Sender string `json:"sender"`
				Text   string `json:"text"`
			}
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024))
			if err := decoder.Decode(&input); err != nil {
				http.Error(w, "senderとtextを持つJSONを指定してください", http.StatusBadRequest)
				return
			}
			if decoder.Decode(new(any)) != io.EOF {
				http.Error(w, "JSONは1件だけ指定してください", http.StatusBadRequest)
				return
			}
			accepted, err := service.Submit(r.Context(), input.Sender, input.Text)
			if errors.Is(err, ErrInvalidInput) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if err != nil {
				log.Printf("conversation: 受付に失敗しました: %v", err)
				http.Error(w, "依頼を受け付けられませんでした", http.StatusInternalServerError)
				return
			}
			writeJSON(w, http.StatusAccepted, map[string]any{"accepted_at": accepted})
		case http.MethodGet:
			since, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("since"))
			if err != nil {
				http.Error(w, "sinceにタイムゾーン付きのRFC3339日時を指定してください", http.StatusBadRequest)
				return
			}
			records := []map[string]any{}
			for _, record := range service.Since(since) {
				sender := record.Sender
				if sender == "" {
					sender = record.Source
				}
				if sender == "" {
					sender = record.Role
				}
				records = append(records, map[string]any{"id": record.ID, "role": record.Role, "source": record.Source, "sender": sender,
					"recipient": record.Recipient, "text": record.Text, "created_at": record.CreatedAt, "error": record.Error})
			}
			writeJSON(w, http.StatusOK, map[string]any{"records": records})
		default:
			methodNotAllowed(w, "GET, POST")
		}
	})
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	w.WriteHeader(http.StatusMethodNotAllowed)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("conversation: 応答の書き出し: %v", err)
	}
}
