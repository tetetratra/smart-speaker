// Package screenupdates は音声に接続していない画面にも、既存の WebSocket で更新を知らせる。
package screenupdates

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/features/theme"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

// RegisterWS はテーマと表示中のリソースの通知を同じ接続で扱う。既存のテーマ操作と URL は変更しない。
func RegisterWS(mux *http.ServeMux, store *theme.Store, operations screenoperation.Recorder, watches map[string]plugin.WatchResource) {
	mux.HandleFunc("/ws/theme", func(w http.ResponseWriter, r *http.Request) {
		if store == nil {
			http.Error(w, "テーマを利用できません", http.StatusServiceUnavailable)
			return
		}
		// テーマは既存仕様を保つが、以前は同じ画面からしか読めなかった更新の合図を他サイトへ広げない。
		allowWatch := acceptsResourceOrigin(r)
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
		send := func(data any) error {
			writeCtx, stop := context.WithTimeout(ctx, 2*time.Second)
			defer stop()
			err := wsjson.Write(writeCtx, conn, data)
			if err != nil {
				cancel()
			}
			return err
		}
		go func() {
			defer cancel()
			// 画面を移動したら前の購読を終了する。表示中の画面がない場合、ランナーへの接続もない。
			var unwatch context.CancelFunc
			var done chan struct{}
			stopWatch := func() {
				if unwatch != nil {
					unwatch()
					<-done
					unwatch = nil
				}
			}
			defer stopWatch()
			for {
				_, data, err := conn.Read(ctx)
				if err != nil {
					return
				}
				var request struct {
					Type     string `json:"type"`
					Mode     string `json:"mode"`
					Resource string `json:"resource"`
				}
				if err := json.Unmarshal(data, &request); err != nil {
					continue
				}
				if request.Type == "watch_resource" {
					if !allowWatch {
						continue
					}
					stopWatch()
					if watch := watches[request.Resource]; watch != nil {
						var watchCtx context.Context
						watchCtx, unwatch = context.WithCancel(ctx)
						done = make(chan struct{})
						go func(resource string) {
							defer close(done)
							watch(watchCtx, func(available bool) {
								if watchCtx.Err() == nil {
									_ = send(map[string]any{"type": "resource_update", "resource": resource, "available": available})
								}
							})
						}(request.Resource)
					}
					continue
				}
				if request.Type != "set_theme" {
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
			if send(map[string]any{"type": "theme", "mode": store.Mode(), "error": message}) != nil {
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

// 転送された内部接続は HTTP でも、ブラウザーは HTTPS のことがあるため、公開 Host を照合する。
// 5173 → 8081 は web/src/shared/backend.ts で開発用フロントエンドが使う組み合わせ。
func acceptsResourceOrigin(r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err != nil || (origin.Scheme != "http" && origin.Scheme != "https") || origin.Host == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" {
		return false
	}
	if strings.EqualFold(origin.Host, r.Host) {
		return true
	}
	target := url.URL{Host: r.Host}
	return origin.Port() == "5173" && target.Port() == "8081" && strings.EqualFold(origin.Hostname(), target.Hostname())
}
