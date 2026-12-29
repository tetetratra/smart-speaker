package aiusage

import (
	"encoding/json"
	"net/http"
)

func RegisterHTTP(mux *http.ServeMux, s *Store) {
	mux.HandleFunc("GET /api/ai-usage", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if s == nil {
			http.Error(w, errUnavailable.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s.snapshot(r.URL.Query().Get("id")))
	})
}
