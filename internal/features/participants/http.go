package participants

import (
	"encoding/json"
	"net/http"
)

func RegisterHTTP(mux *http.ServeMux, store *Store) {
	mux.HandleFunc("/api/participants", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"participants": store.Names()})
	})
}
