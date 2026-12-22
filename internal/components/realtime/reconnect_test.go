package realtime

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/decision"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/types"
	"nhooyr.io/websocket"
)

func TestReconnectEightExponentialWaitsAndNoNinthRetry(t *testing.T) {
	var r reconnectState
	now := time.Unix(100, 0)
	if !r.canStart(now) {
		t.Fatal("初回接続を遅らせてはいけません")
	}
	r.started()
	if r.attempts != 0 {
		t.Fatal("初回は再試行ではありません")
	}
	start := now
	for i, seconds := range []int{1, 2, 4, 8, 16, 32, 64, 128} {
		r.failed(now)
		next := now.Add(time.Duration(seconds) * time.Second)
		if !r.deadline.Equal(next) || r.canStart(next.Add(-time.Nanosecond)) || !r.canStart(next) {
			t.Fatalf("%d 回目の待機: %v", i+1, r)
		}
		r.started()
		now = next
	}
	r.failed(now)
	if !r.exhausted || r.attempts != 8 || now.Sub(start) != 255*time.Second || r.canStart(now.Add(time.Hour)) {
		t.Fatalf("再試行を終えていません: %v", r)
	}
}

func TestAllConnectionEntrancesShareTheSameBlockedState(t *testing.T) {
	s := newTestStage(t)
	s.transport, s.ready = nil, false
	now := time.Unix(100, 0)
	s.connectionNow = func() time.Time { return now }
	s.reconnect = reconnectState{attempts: 3, deadline: now.Add(8 * time.Second)}
	s.peers = map[string]bool{"phone": true}
	epoch := s.epoch
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, e := range []types.Event{
		types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{PeerID: "phone", Connected: true}},
		types.EventRTCPeerAudioFrame{RTCPeerAudioFrame: types.RTCPeerAudioFrame{PeerID: "phone", PCM: []byte{0, 0}, SampleRate: 24000, Channels: 1}},
		types.EventResponseRequest{ResponseRequest: types.ResponseRequest{Text: "再試行中の読み上げ"}},
	} {
		s.handle(ctx, e)
	}
	s.tick(ctx, now)
	if s.epoch != epoch || s.connecting || len(s.pendingAudio) > 0 || len(s.pendingRequests) > 0 {
		t.Fatal("接続入口が待機を飛ばしました")
	}
	s.handle(ctx, types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{PeerID: "phone", Connected: false}})
	if s.retryTimer != nil || s.reconnect.attempts != 3 || !s.reconnect.deadline.Equal(now.Add(8*time.Second)) {
		t.Fatal("最後の端末の切断で再試行が始まったか、上限が戻りました", s.reconnect)
	}
	s.reconnect = reconnectState{attempts: maxReconnectAttempts, exhausted: true}
	s.handle(ctx, types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{PeerID: "phone", Connected: true}})
	s.rotate(ctx) // wake mode の切替もこの経路を使う。
	s.tick(ctx, now.Add(time.Hour))
	if s.connecting || s.retryTimer != nil || !s.reconnect.exhausted {
		t.Fatal("つなぎ直しや設定変更で打ち切りを解除しました")
	}
}

func TestConfiguredSocketStillExhaustsWhenProviderRejectsIt(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 9*time.Second)
	defer cancel()
	var attempts atomic.Int32
	var modelRequests atomic.Int32
	dialed := make(chan int, 16)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(attempts.Add(1))
		dialed <- n
		if n == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			fmt.Fprint(w, `{"error":{"code":"credit_balance_exhausted","message":"synthetic gateway refusal"}}`)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		if err = c.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created"}`)); err != nil {
			return
		}
		_, config, err := c.Read(ctx)
		if err != nil {
			return
		}
		if !strings.Contains(string(config), "session.update") {
			t.Errorf("not a configuration frame: %s", config)
			return
		}
		for _, data := range []string{
			`{"type":"session.updated"}`,
			`{"type":"error","error":{"code":"credit_balance_exhausted","message":"synthetic refusal after configuration"}}`,
		} {
			if err = c.Write(ctx, websocket.MessageText, []byte(data)); err != nil {
				return
			}
		}
		for {
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			if strings.Contains(string(raw), "response.create") {
				modelRequests.Add(1)
			}
		}
	}))
	defer func() { cancel(); api.Close() }()
	rt, err := newSpeechStages(Config{APIKey: "local-fake", Endpoint: api.URL, Generation: generation.NewStore(), Pause: playbackpause.NewStore()})
	if err != nil {
		t.Fatal(err)
	}
	s := rt.Talk.s
	var fakeNow atomic.Int64
	start := time.Now().Add(time.Minute)
	fakeNow.Store(start.UnixNano())
	s.connectionNow = func() time.Time { return time.Unix(0, fakeNow.Load()) }
	go s.run(ctx)
	errors := make(chan string, 16)
	for i, from := range []<-chan types.Event{s.session.Downstream, s.input.Downstream, s.response.Downstream} {
		go func() {
			for e := range from {
				if i != 2 {
					continue
				}
				if in, ok := e.(types.EventConversationInput); ok && in.ConversationInput.Error != "" {
					errors <- in.ConversationInput.Error
				}
			}
		}()
	}
	peer := types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{PeerID: "phone", Connected: true}}
	s.queue.Push(incoming{event: peer})
	expect := func(want int) {
		t.Helper()
		select {
		case n := <-dialed:
			if n != want {
				t.Fatal("attempt", n, "expected", want)
			}
		case <-ctx.Done():
			t.Fatal("dial timeout", want)
		}
		select {
		case e := <-errors:
			if !strings.Contains(e, "synthetic") {
				t.Fatal(e)
			}
		case <-ctx.Done():
			t.Fatal("error not reported", want)
		}
	}
	expect(1)
	now := start
	for i, seconds := range []int{1, 2, 4, 8, 16, 32, 64, 128} {
		now = now.Add(time.Duration(seconds) * time.Second)
		fakeNow.Store(now.Add(-time.Nanosecond).UnixNano())
		s.queue.Push(incoming{event: peer})
		s.queue.Push(incoming{event: types.EventRTCPeerAudioFrame{RTCPeerAudioFrame: types.RTCPeerAudioFrame{PeerID: "phone", PCM: []byte{0, 0}, SampleRate: 24000, Channels: 1}}})
		s.queue.Push(incoming{event: types.EventResponseRequest{ResponseRequest: types.ResponseRequest{Text: "待機中"}}})
		s.queue.Push(incoming{event: now.Add(-time.Nanosecond)})
		select {
		case n := <-dialed:
			t.Fatal("期限前の接続", n)
		case <-time.After(12 * time.Millisecond):
		}
		fakeNow.Store(now.UnixNano())
		s.queue.Push(incoming{event: reconnectDue(now)})
		expect(i + 2)
	}
	fakeNow.Store(now.Add(time.Hour).UnixNano())
	for range 20 {
		s.queue.Push(incoming{event: peer})
		s.queue.Push(incoming{event: now.Add(time.Hour)})
	}
	select {
	case n := <-dialed:
		t.Fatal("上限後の接続", n)
	case <-time.After(60 * time.Millisecond):
	}
	if modelRequests.Load() != 0 {
		t.Fatal("接続確認でモデルを呼びました")
	}
	cancel()
}

func TestOnlyCompletedProviderResponseResetsRetryBudget(t *testing.T) {
	s := newTestStage(t)
	s.ready = false
	s.reconnect.attempts = 5
	serverEventForTest(s, map[string]any{"type": "session.created"})
	if s.ready || s.reconnect.attempts != 5 {
		t.Fatal("session.createdで回復とみなしました")
	}
	serverEventForTest(s, map[string]any{"type": "session.updated"})
	if !s.ready || s.reconnect.attempts != 5 {
		t.Fatal("設定上の準備完了だけで回復とみなしました")
	}
	serverEventForTest(s, voiceWireEvent("response.done", "probe", "failed", nil))
	if s.reconnect.attempts != 5 {
		t.Fatal("失敗した応答で回復とみなしました")
	}
	startVoice(t, s, "recovered")
	s.decisionFinished(t.Context(), decisionDone{turn: s.voice, transcript: "こんにちは", result: decision.Result{Reply: "こんにちは。"}})
	if s.reconnect != (reconnectState{}) {
		t.Fatal("正常応答後も古い再試行回数が残りました")
	}
	s.reconnect.failed(time.Unix(1, 0))
	if !s.reconnect.deadline.Equal(time.Unix(2, 0)) {
		t.Fatal("回復後に1秒から数え直しませんでした")
	}
}

// 設定までは通った8回目を端末切断で取り消しても「失敗」にはしない。
func TestIntentionalCloseDoesNotExhaustAnUnfailedRetry(t *testing.T) {
	s := newTestStage(t)
	now := time.Unix(100, 0)
	s.connectionNow = func() time.Time { return now }
	s.reconnect = reconnectState{attempts: 8, retrying: true}
	s.pauseReconnect()
	if s.reconnect.exhausted || s.reconnect.attempts != 7 || !s.reconnect.deadline.Equal(now.Add(128*time.Second)) {
		t.Fatal(s.reconnect)
	}
}

func TestSessionSetupTimeoutEntersSameRetryAndDropsPendingInput(t *testing.T) {
	s := newTestStage(t)
	s.transport, s.ready, s.connecting = nil, false, true
	now := time.Unix(100, 0)
	s.connectionNow = func() time.Time { return now }
	s.setupDeadline = now
	s.pendingAudio = [][]byte{{1, 2}}
	s.pendingRequests = []types.ResponseRequest{{Text: "失効する読み上げ"}}
	s.tick(t.Context(), now)
	if s.connecting || s.ready || !s.reconnect.deadline.Equal(now.Add(time.Second)) || len(s.pendingAudio) != 0 || len(s.pendingRequests) != 0 {
		t.Fatal("設定未完了の扱いが接続エラーと違います", s.reconnect)
	}
}

func TestAudioQueueDoesNotDropConnectionEvents(t *testing.T) {
	frame := incoming{event: types.EventRTCPeerAudioFrame{}}
	pending := make([]incoming, maxQueuedAudioFrames)
	for i := range pending {
		pending[i] = frame
	}
	if _, ok := boundQueuedAudio(pending, frame); ok {
		t.Fatal("上限を超えて音声を受け取りました")
	}
	if _, ok := boundQueuedAudio(pending, incoming{epoch: 2, err: context.Canceled}); !ok {
		t.Fatal("音声が上限に達したため切断が通知されません")
	}
}
