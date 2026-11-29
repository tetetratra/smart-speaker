package playbackpause

import (
	"context"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// holdStage は、一時停止の hook だけを付けたステージで、音声フレームを1つ受け取らせる。受け取れたら done が閉じる。
func holdStage(t *testing.T, store *Store) (done chan struct{}) {
	t.Helper()
	st := &graph.Stage{Upstream: make(chan types.Event, 1)}
	AttachHold(st, store)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done = make(chan struct{})
	st.Upstream <- types.EventAudioFrame{}
	go func() {
		if _, ok := st.Receive(ctx); ok {
			close(done)
		}
	}()
	return done
}

func received(done chan struct{}, within time.Duration) bool {
	select {
	case <-done:
		return true
	case <-time.After(within):
		return false
	}
}

func TestHoldUntilResume(t *testing.T) {
	store := NewStore()
	store.SpeechStarted()
	store.SpeechStopped(time.Hour)
	done := holdStage(t, store)
	if received(done, 50*time.Millisecond) {
		t.Fatal("止めている間に音声フレームを受け取りました")
	}
	store.Resume()
	if !received(done, time.Second) {
		t.Fatal("再開しても音声フレームを受け取れません")
	}
}

func TestPassWhenNotPaused(t *testing.T) {
	if !received(holdStage(t, NewStore()), time.Second) {
		t.Fatal("止めていないのに音声フレームを受け取れません")
	}
}

func TestResumeIgnoredWhileSpeaking(t *testing.T) {
	store := NewStore()
	store.SpeechStarted()
	done := holdStage(t, store)
	store.Resume()
	if received(done, 50*time.Millisecond) {
		t.Fatal("話している間に再開しました")
	}
	store.SpeechStopped(time.Hour)
	store.Resume()
	if !received(done, time.Second) {
		t.Fatal("話し終えたあとの再開で音声フレームを受け取れません")
	}
}

func TestAutoResumeAfterSpeechStopped(t *testing.T) {
	store := NewStore()
	store.SpeechStarted()
	done := holdStage(t, store)
	store.SpeechStopped(20 * time.Millisecond)
	if !received(done, time.Second) {
		t.Fatal("話し終えてから時間がたっても自動で再開しません")
	}
}

func TestSpeechStartCancelsAutoResume(t *testing.T) {
	store := NewStore()
	store.SpeechStarted()
	store.SpeechStopped(20 * time.Millisecond)
	store.SpeechStarted()
	done := holdStage(t, store)
	if received(done, 100*time.Millisecond) {
		t.Fatal("また話し始めたのに自動で再開しました")
	}
}

func TestResetWhileSpeaking(t *testing.T) {
	store := NewStore()
	store.SpeechStarted()
	done := holdStage(t, store)
	store.Reset()
	if !received(done, time.Second) {
		t.Fatal("接続が切れたときの再開で音声フレームを受け取れません")
	}
}

func TestOtherEventsPass(t *testing.T) {
	store := NewStore()
	store.SpeechStarted()
	st := &graph.Stage{Upstream: make(chan types.Event, 1)}
	AttachHold(st, store)
	st.Upstream <- types.EventSpeechStart{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, ok := st.Receive(ctx); !ok {
		t.Fatal("音声フレーム以外のイベントまで止めました")
	}
}
