package globalstate

import (
	"encoding/json"
	"net/http"
)

// RegisterHTTP は一覧画面に読み取り専用の状態一覧を提供する。
// 更新・削除は既存のアクション実行経路を利用する。
func RegisterHTTP(mux *http.ServeMux, store *Store) {
	mux.HandleFunc("GET /api/global-states", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{"states": store.Snapshot()})
	})
}
