package brain

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestActivityConcurrentRequests(t *testing.T) {
	s := &ActivityStore{}
	setting := s.ScreenSetting()
	ch, cancel := setting.Subscribe()
	defer cancel()
	first, second := s.begin(), s.begin()
	<-ch
	if setting.Snapshot()["processing"] != true {
		t.Fatal("処理中")
	}
	first()
	if setting.Snapshot()["processing"] != true {
		t.Fatal("別の処理が継続中")
	}
	second()
	<-ch
	if setting.Snapshot()["processing"] != false {
		t.Fatal("処理終了")
	}
}

type activityTransport func(*http.Request) (*http.Response, error)

func (f activityTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestActivityTracksRequestUntilNoReply(t *testing.T) {
	api := &fakeAPI{replies: []string{`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"no_reply\":true}"}]}]}`}}
	s := testStage(t, api, &lightTool{})
	s.cfg.Activity = &ActivityStore{}
	s.node.Upstream = make(chan types.Event)
	entered, release := make(chan struct{}), make(chan struct{})
	transport := s.cfg.Client.Transport
	s.cfg.Client.Transport = activityTransport(func(r *http.Request) (*http.Response, error) {
		close(entered)
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		return transport.RoundTrip(r)
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); s.run(ctx) }()
	ch, unsubscribe := s.cfg.Activity.subscribe()
	defer unsubscribe()
	s.node.Upstream <- types.EventBrainRequest{BrainRequest: types.BrainRequest{RequestID: "text"}}
	select {
	case <-entered:
	case <-time.After(time.Second * 5):
		t.Fatal("API呼び出しなし")
	}
	select {
	case <-ch:
	case <-time.After(time.Second * 5):
		t.Fatal("開始通知なし")
	}
	if !s.cfg.Activity.processing() {
		t.Fatal("APIの応答待ち")
	}
	close(release)
	select {
	case <-ch:
	case <-time.After(time.Second * 5):
		t.Fatal("終了通知なし")
	}
	if s.cfg.Activity.processing() {
		t.Fatal("無応答でも終了")
	}
	cancel()
	<-done
}
