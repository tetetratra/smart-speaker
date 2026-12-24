package actions

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
)

func RegisterHTTP(mux *http.ServeMux, runtime *Runtime) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if runtime == nil {
			http.Error(w, "アクション機能を利用できません", 503)
			return
		}
		collection := r.URL.Path == "/api/actions"
		id := strings.TrimPrefix(r.URL.Path, "/api/actions/")
		executing := !collection && strings.HasSuffix(id, "/execute")
		if executing {
			id = strings.TrimSuffix(id, "/execute")
		}
		fail := func(err error) {
			status := 400
			if errors.Is(err, os.ErrNotExist) {
				status = 404
			} else if errors.Is(err, ErrManualExecution) {
				status = 500
			}
			http.Error(w, err.Error(), status)
		}
		write := func(status int, value any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(value)
		}
		switch {
		case executing && r.Method == http.MethodPost:
			var args map[string]any
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 131072))
			if err := decoder.Decode(&args); err != nil || args == nil {
				http.Error(w, "引数をJSONオブジェクトで指定してください", 400)
				return
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				http.Error(w, "JSONは1件だけ指定してください", 400)
				return
			}
			result, err := runtime.ExecuteManual(r.Context(), id, args)
			if err != nil {
				fail(err)
				return
			}
			write(200, map[string]any{"result": result})
		case executing:
			w.Header().Set("Allow", "POST")
			w.WriteHeader(405)
		case collection && r.Method == http.MethodGet:
			write(200, map[string]any{"actions": runtime.List()})
		case (collection && r.Method == http.MethodPost) || (!collection && r.Method == http.MethodPut):
			var spec Spec
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 131072))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&spec); err != nil {
				fail(err)
				return
			}
			if err := decoder.Decode(new(any)); err != io.EOF {
				http.Error(w, "JSONは1件だけ指定してください", 400)
				return
			}
			if collection {
				id = ""
			}
			a, err := runtime.Store.Save(id, spec)
			if err != nil {
				fail(err)
				return
			}
			status := 200
			if collection {
				status = 201
			}
			write(status, map[string]any{"action": a})
		case !collection && r.Method == http.MethodDelete:
			if err := runtime.Store.Delete(id); err != nil {
				fail(err)
				return
			}
			w.WriteHeader(204)
		default:
			w.Header().Set("Allow", "GET, POST, PUT, DELETE")
			w.WriteHeader(405)
		}
	}
	mux.HandleFunc("/api/actions", handler)
	mux.HandleFunc("/api/actions/", handler)
}
