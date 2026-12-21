package conversation

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/tetetratra/smart-speaker/internal/conversation/attachments"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func RegisterHTTP(mux *http.ServeMux, service *Service) {
	mux.HandleFunc("/api/conversation/user", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		var input struct {
			Text               string   `json:"text"`
			Images             []string `json:"images"`
			ModelShouldRespond *bool    `json:"model_should_respond"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 30<<20))
		if err := decoder.Decode(&input); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "画像は合計20MB以内で送ってください", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "textと任意のimagesを持つJSONを指定してください", http.StatusBadRequest)
			return
		}
		if decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "JSONは1件だけ指定してください", http.StatusBadRequest)
			return
		}
		accepted, err := service.SubmitUser(r.Context(), input.Text, input.ModelShouldRespond == nil || *input.ModelShouldRespond, input.Images...)
		if errors.Is(err, ErrEmptyText) || errors.Is(err, attachments.ErrInvalidImage) {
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
	mux.HandleFunc("GET /api/conversation/images/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		data, mediaType, err := service.History.Image(r.PathValue("id"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", mediaType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(data)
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
			snapshot, startID, flags := service.SinceWithBoundary(since)
			for _, record := range snapshot {
				sender := record.Sender
				if sender == "" {
					sender = record.Source
				}
				if sender == "" {
					sender = record.Role
				}
				var savedFlags *types.ConversationFlags
				if f, ok := flags[record.ID]; ok {
					savedFlags = &f
				}
				message := RecordMessage(record, savedFlags)
				message["sender"] = sender
				records = append(records, message)
			}
			response := map[string]any{"records": records, "current_conversation_start_id": startID}
			if service.HistoryCapacity != nil {
				response["history_capacity"] = service.HistoryCapacity.Snapshot()
			}
			writeJSON(w, http.StatusOK, response)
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
