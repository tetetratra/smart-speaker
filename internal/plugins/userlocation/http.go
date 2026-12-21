package userlocation

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/types"
)

const maxLocationRequestBytes = 4 * 1024

// registerLocationAPI は位置情報 API を登録する。deliver が nil でなければ、場所が変わったときに
// その記録を購読可能な記録として会話へ届ける（main では gateway の Deliver）。
func registerLocationAPI(mux *http.ServeMux, store *Store, deliver func(context.Context, types.ConversationInput) error) {
	mux.HandleFunc("/api/location", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, store.Snapshot())
		case http.MethodPost:
			var req struct {
				Place string `json:"place"`
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxLocationRequestBytes)
			decoder := json.NewDecoder(r.Body)
			err := decoder.Decode(&req)
			if err == nil {
				// 本文を最後まで検証してから現在値を更新する。
				if trailingErr := decoder.Decode(new(any)); trailingErr != io.EOF {
					err = trailingErr
					if err == nil {
						err = errors.New("複数のJSON値は指定できません")
					}
				}
			}
			if err != nil {
				var sizeErr *http.MaxBytesError
				if errors.As(err, &sizeErr) {
					http.Error(w, "本文は4KiB以内で指定してください", http.StatusRequestEntityTooLarge)
				} else {
					http.Error(w, "有効なJSONオブジェクトを指定してください", http.StatusBadRequest)
				}
				return
			}
			if strings.TrimSpace(req.Place) == "" {
				http.Error(w, "placeには空でない文字列を指定してください", http.StatusBadRequest)
				return
			}
			current, previous := store.Update(req.Place)
			if deliver != nil && (previous == nil || previous.Place != current.Place) {
				input, metadata := locationChangedInput(current, previous)
				if err := deliver(types.WithScheduleMetadata(r.Context(), metadata), input); err != nil {
					log.Printf("位置情報: 場所の変化を会話へ届けられません: %v", err)
				}
			}
			writeJSON(w, http.StatusOK, current)
		default:
			w.Header().Set("Allow", "GET, POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
}

// locationChangedInput は、場所の変化を会話へ届ける記録を作る。
// AIは文脈に入れるだけで、その場では話さない（帰宅後の会話で「お仕事お疲れ様」などと言えるようにするため）。
// ホワイトボードには出す。
// 初めて受け取ったときは、前の場所がないので previous_place を nil（JSON では null）にする。
func locationChangedInput(current Record, previous *Record) (types.ConversationInput, map[string]any) {
	text := "ユーザーの居場所が「" + current.Place + "」になりました。"
	var previousPlace any
	if previous != nil {
		text = "ユーザーの居場所が「" + previous.Place + "」から「" + current.Place + "」に変わりました。"
		previousPlace = previous.Place
	}
	record := types.ConversationInput{
		ID:     "location/" + uuid.NewString(),
		Role:   types.RoleSystem,
		Source: Source,
		Title:  "現在地：" + current.Place,

		CreatedAt: current.UpdatedAt.In(time.Local),
		External:  true, Record: types.ConversationRecord{Text: text},
	}
	return record.WithFlags(types.ConversationFlags{Subscribable: true, RetainTitleOnly: true}), map[string]any{"place": current.Place, "previous_place": previousPlace}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("位置情報: 応答を書き出せません: %v", err)
	}
}
