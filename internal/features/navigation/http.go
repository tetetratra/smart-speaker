package navigation

import (
	"encoding/json"
	"net/http"

	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
)

// RegisterHTTP はブラウザ自身で完了した手動の画面移動を記録する。
// AI の navigate_screen はツールの結果に記録されるため、この API を呼ばない。
func RegisterHTTP(mux *http.ServeMux, operations screenoperation.Recorder) {
	mux.HandleFunc("/api/navigation", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var request struct {
			Screen string `json:"screen"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&request); err != nil {
			http.Error(w, "移動先の画面を指定してください", http.StatusBadRequest)
			return
		}
		label, ok := screenNames[request.Screen]
		if !ok {
			http.Error(w, "移動先の画面が不正です", http.StatusBadRequest)
			return
		}
		operations.Record(r.Context(), "画面移動", "「"+label+"」画面を開いた。")
		w.WriteHeader(http.StatusNoContent)
	})
}

var screenNames = map[string]string{
	"live": "メイン", "scenes": "リモコン", "memory": "メモリ",
	"schedules": "スケジュール", "actions": "アクション", "settings": "設定", "participants": "会話相手一覧",
}
