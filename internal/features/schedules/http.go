package schedules

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
)

// RegisterHTTP は、画面からスケジュールを一覧・追加・変更・削除する API を mux に登録する。
func RegisterHTTP(mux *http.ServeMux, service *Service, operations screenoperation.Recorder) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if service == nil {
			http.Error(w, "スケジュール機能を利用できません", 503)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/schedules/")
		collection := r.URL.Path == "/api/schedules"
		testing := !collection && strings.HasSuffix(id, "/test")
		if testing {
			id = strings.TrimSuffix(id, "/test")
		}
		decode := func(value any) bool {
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
			d.DisallowUnknownFields()
			if err := d.Decode(value); err != nil {
				http.Error(w, "有効なJSONを指定してください", 400)
				return false
			}
			if err := d.Decode(new(any)); err != io.EOF {
				http.Error(w, "JSONは1件だけ指定してください", 400)
				return false
			}
			return true
		}
		fail := func(err error) {
			status := 400
			if errors.Is(err, os.ErrNotExist) {
				status = 404
			} else if errors.Is(err, ErrTestExecution) {
				status = 500
			}
			http.Error(w, err.Error(), status)
		}
		switch {
		case testing && r.Method == http.MethodPost:
			var input struct {
				Event json.RawMessage `json:"event"`
			}
			if !decode(&input) {
				return
			}
			if err := service.Test(r.Context(), id, input.Event); err != nil {
				fail(err)
				return
			}
			operations.Record(r.Context(), "スケジュールのテスト", fmt.Sprintf("スケジュール（ID: %s）をテスト実行した。イベント: %s", id, input.Event))
			writeJSON(w, 200, map[string]any{"status": "succeeded"})
		case collection && r.Method == http.MethodGet:
			writeJSON(w, 200, map[string]any{"schedules": service.List(), "sources": triggerSourceList(service)})
		case collection && r.Method == http.MethodPost:
			var spec Spec
			if !decode(&spec) {
				return
			}
			schedule, err := service.Create(spec, time.Now())
			if err != nil {
				fail(err)
				return
			}
			details, _ := json.Marshal(schedule.Spec)
			operations.Record(r.Context(), "スケジュール追加", fmt.Sprintf("スケジュール（ID: %s）を追加した。内容: %s", schedule.ID, details))
			writeJSON(w, 201, map[string]any{"schedule": schedule})
		case !collection && !testing && r.Method == http.MethodPut:
			var spec Spec
			if !decode(&spec) {
				return
			}
			schedule, err := service.Update(id, spec, time.Now())
			if err != nil {
				fail(err)
				return
			}
			details, _ := json.Marshal(schedule.Spec)
			operations.Record(r.Context(), "スケジュール編集", fmt.Sprintf("スケジュール（ID: %s）を変更した。内容: %s", schedule.ID, details))
			writeJSON(w, 200, map[string]any{"schedule": schedule})
		case !collection && !testing && r.Method == http.MethodDelete:
			if err := service.Delete(id); err != nil {
				fail(err)
				return
			}
			operations.Record(r.Context(), "スケジュール削除", fmt.Sprintf("スケジュール（ID: %s）を削除した。", id))
			w.WriteHeader(204)
		default:
			if testing {
				w.Header().Set("Allow", "POST")
			} else if collection {
				w.Header().Set("Allow", "GET, POST")
			} else {
				w.Header().Set("Allow", "PUT, DELETE")
			}
			w.WriteHeader(405)
		}
	}
	mux.HandleFunc("/api/schedules", handler)
	mux.HandleFunc("/api/schedules/", handler)
}

// triggerSource は、画面のスケジュールの編集で trigger.source に選べる記録の Source。
type triggerSource struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// triggerSourceList は、trigger.source に指定できる記録の Source を名前順に並べて返す。
func triggerSourceList(service *Service) []triggerSource {
	sources := service.Sources()
	list := make([]triggerSource, 0, len(sources))
	for name, description := range sources {
		list = append(list, triggerSource{Name: name, Description: description})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("http: encode response: %v", err)
	}
}
