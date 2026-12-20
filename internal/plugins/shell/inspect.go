package shell

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"time"

	"github.com/tetetratra/smart-speaker/internal/shellinspect"
)

func inspectionTransport(socket string) *http.Transport {
	return &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", socket)
		},
		DisableKeepAlives:      true,
		ResponseHeaderTimeout:  3 * time.Second,
		MaxResponseHeaderBytes: 8 << 10,
	}
}

func (p *Plugin) RegisterHTTP(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/shell/status", p.status)
	mux.HandleFunc("GET /api/shell/updates", p.updates)
}

// inspectionResponse はパスと宛先を画面から受け取らない。リダイレクトやブラウザーの認証情報も渡さない。
func (p *Plugin) inspectionResponse(ctx context.Context, path, mediaType string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://shell"+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := p.inspectTransport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	actual, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || res.StatusCode != http.StatusOK || actual != mediaType {
		res.Body.Close()
		return nil, fmt.Errorf("unexpected inspection response")
	}
	return res.Body, nil
}

func (p *Plugin) status(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.RawQuery != "" {
		http.Error(w, "パスは指定できません", http.StatusBadRequest)
		return
	}
	if p.socket == "" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(shellinspect.Status{})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	body, err := p.inspectionResponse(ctx, shellinspect.StatusPath, "application/json")
	if err != nil {
		http.Error(w, "シェル実行環境の状態を取得できません", http.StatusBadGateway)
		return
	}
	defer body.Close()
	var status shellinspect.Status
	raw, err := io.ReadAll(io.LimitReader(body, shellinspect.MaxBody+1))
	if err != nil || len(raw) > shellinspect.MaxBody || json.Unmarshal(raw, &status) != nil || !status.Enabled {
		http.Error(w, "シェル実行環境の状態を取得できません", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}

func (p *Plugin) updates(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.RawQuery != "" {
		http.Error(w, "パスは指定できません", http.StatusBadRequest)
		return
	}
	if p.socket == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()
	body, err := p.inspectionResponse(ctx, shellinspect.UpdatesPath, "text/event-stream")
	if err != nil {
		http.Error(w, "シェル実行環境の更新に接続できません", http.StatusBadGateway)
		return
	}
	defer body.Close()
	w.Header().Set("Content-Type", "text/event-stream")
	scan := bufio.NewScanner(body)
	scan.Buffer(make([]byte, 128), 128)
	for scan.Scan() {
		if scan.Text() == "" {
			continue
		}
		if scan.Text() != shellinspect.UpdateLine {
			return
		}
		// ランナーからは固定の通知だけを転送する。ファイル名・本文や任意のイベントは載せない。
		if _, err := fmt.Fprint(w, shellinspect.UpdateLine+"\n\n"); err != nil {
			return
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			return
		}
	}
}
