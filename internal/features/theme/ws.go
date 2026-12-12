package theme

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"nhooyr.io/websocket"
)

// RegisterWSは、画面にテーマを知らせ、設定画面からの切り替えを受け付ける WebSocket を登録する。
// つないだ直後と変更のたびに {"type":"theme","mode":...} を送る。保存に失敗したときは、送ってきた接続にだけ error を付けて返す。
func RegisterWS(mux *http.ServeMux, store *Store, operations screenoperation.Recorder) {
	mux.HandleFunc("/ws/theme", func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			http.Error(w, "テーマを利用できません", http.StatusServiceUnavailable)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		changed, unsubscribe := store.Subscribe()
		defer unsubscribe()
		failures := make(chan string)
		go func() {
			defer cancel()
			for {
				_, data, err := conn.Read(ctx)
				if err != nil {
					return
				}
				var request struct {
					Type string `json:"type"`
					Mode string `json:"mode"`
				}
				if err := json.Unmarshal(data, &request); err != nil || request.Type != "set_theme" {
					continue
				}
				if err := store.SetMode(request.Mode); err != nil {
					select {
					case failures <- "テーマを保存できませんでした":
					case <-ctx.Done():
						return
					}
				} else {
					operations.Record(ctx, "テーマ変更", "テーマを「"+request.Mode+"」に変更した。")
				}
			}
		}()

		message := ""
		for {
			data, _ := json.Marshal(map[string]any{"type": "theme", "mode": store.Mode(), "error": message})
			writeCtx, stop := context.WithTimeout(ctx, 2*time.Second)
			err := conn.Write(writeCtx, websocket.MessageText, data)
			stop()
			if err != nil {
				return
			}
			message = ""
			select {
			case <-ctx.Done():
				return
			case <-changed:
			case message = <-failures:
			}
		}
	})
}
