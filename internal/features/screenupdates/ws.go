// Package screenupdates は、既存の会話 WebSocket を通じた設定と画面の更新を扱う。
package screenupdates

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// Setting はストアの現在値と変更通知を WebSocket メッセージにつなぐ。
// コマンドの検証、保存、記録は設定を持つ機能に任せる。
type Setting struct {
	StateType, CommandType, ResultType string
	Subscribe                          func() (<-chan struct{}, func())
	Snapshot                           func() map[string]any
	Apply                              func(context.Context, json.RawMessage) string
}

// WatchResource は画面を開いている間だけ変更を通知する。初回・再接続時にも true、通知元の切断時は false を知らせる。
// 値やファイル内容は通知に含めず、画面が既存の HTTP API から最新値を読み直す。
type WatchResource func(context.Context, func(available bool))

type Config struct {
	Settings []Setting
	Watches  map[string]WatchResource
}

// Session は /ws/chat の接続1本分の購読を持つ。接続の読み書きや再接続は管理しない。
type Session struct {
	ctx        context.Context
	cancel     context.CancelFunc
	wait       sync.WaitGroup
	settings   []*settingSession
	watches    map[string]WatchResource
	send       func(map[string]any)
	allowWatch bool
	unwatch    context.CancelFunc
	watchDone  chan struct{}
}

type settingSession struct {
	Setting
	// 現在値を読む順と送る順をそろえる。変更結果が先に届き、古い通知が後から画面を戻さないようにする。
	mu sync.Mutex
}

func (s *settingSession) publish(send func(map[string]any), kind string, result string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	msg := s.Snapshot()
	msg["type"] = kind
	if kind == s.ResultType {
		msg["error"] = result
	}
	send(msg)
}

func (c Config) Open(r *http.Request, send func(map[string]any)) *Session {
	ctx, cancel := context.WithCancel(r.Context())
	s := &Session{ctx: ctx, cancel: cancel, watches: c.Watches, send: send, allowWatch: AcceptsResourceOrigin(r)}
	for _, config := range c.Settings {
		setting := &settingSession{Setting: config}
		s.settings = append(s.settings, setting)
		// 先に購読し、接続時にも現在値を送る。取得中の変更は次の通知で取り直す。
		changed, unsubscribe := setting.Subscribe()
		s.wait.Add(1)
		go func() {
			defer s.wait.Done()
			defer unsubscribe()
			for ctx.Err() == nil {
				setting.publish(send, setting.StateType, "")
				select {
				case <-ctx.Done():
					return
				case <-changed:
				}
			}
		}()
	}
	return s
}

func (s *Session) Handle(kind string, data json.RawMessage) bool {
	if kind == "watch_resource" {
		if s.allowWatch {
			var request struct {
				Resource string `json:"resource"`
			}
			if json.Unmarshal(data, &request) == nil {
				s.watch(request.Resource)
			}
		}
		return true
	}
	for _, setting := range s.settings {
		if setting.Apply != nil && kind == setting.CommandType {
			result := setting.Apply(s.ctx, data)
			if setting.ResultType != "" {
				setting.publish(s.send, setting.ResultType, result)
			}
			return true
		}
	}
	return false
}

func (s *Session) Close() {
	s.cancel()
	s.stopWatch()
	s.wait.Wait()
}

// 画面を移動したら前の購読を終了する。表示中の画面がない場合、ランナーへの接続もない。
func (s *Session) stopWatch() {
	if s.unwatch != nil {
		s.unwatch()
		<-s.watchDone
		s.unwatch = nil
	}
}

func (s *Session) watch(resource string) {
	s.stopWatch()
	if watch := s.watches[resource]; watch != nil {
		ctx, cancel := context.WithCancel(s.ctx)
		s.unwatch = cancel
		done := make(chan struct{})
		s.watchDone = done
		go func() {
			defer close(done)
			watch(ctx, func(available bool) {
				if ctx.Err() == nil {
					s.send(map[string]any{"type": "resource_update", "resource": resource, "available": available})
				}
			})
		}()
	}
}

// 転送された内部接続は HTTP でも、ブラウザーは HTTPS のことがあるため、公開 Host を照合する。
// 5173 → 8081 は web/src/shared/backend.ts で開発用フロントエンドが使う組み合わせ。
// AcceptsResourceOrigin は、機密性のあるリソースを同一オリジンの画面にだけ提供する。
func AcceptsResourceOrigin(r *http.Request) bool {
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
