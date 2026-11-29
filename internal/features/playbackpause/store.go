// Package playbackpause は、ユーザーが話し始めたときの読み上げの一時停止を持つ。
//
// 話し始めた時点では相槌か割り込みかが分からないので、読み上げを捨てずに止めておき、振り分けの結果で再開するか捨てるかを決める。
// 止めるのは送出の直前（audiopace の受信）で、止めている間に届いた音声はその前のキューにたまる。
// 捨てるときは世代を進めるだけで、たまった音声は世代のフィルタが捨てる。
package playbackpause

import (
	"context"
	"sync"
	"time"

	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// AutoResumeAfter は、話し終わってから振り分けの結果が来ないときに、自動で再開するまでの時間。
// 書き起こしの失敗など、結果が来ないまれな場合の保険。ふつうは書き起こしと振り分けの結果で再開する。
const AutoResumeAfter = 5 * time.Second

// Store は一時停止の状態の正本。話し始め・話し終わりは realtime が、再開は会話の流れが知らせる。
type Store struct {
	mu       sync.Mutex
	paused   bool
	speaking bool
	timer    *time.Timer
	// changed は、止めている状態が解けたら閉じる。待っている側はこれで起きる。
	changed chan struct{}
}

func NewStore() *Store {
	return &Store{changed: make(chan struct{})}
}

// SpeechStarted は、ユーザーが話し始めたので読み上げを止める。自動再開の予約があれば取り消す。
func (s *Store) SpeechStarted() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = true
	s.speaking = true
	s.stopTimer()
}

// SpeechStopped は、ユーザーが話し終えたので、after たっても再開されなければ自動で再開するよう予約する。
func (s *Store) SpeechStopped(after time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.speaking = false
	if !s.paused {
		return
	}
	s.stopTimer()
	s.timer = time.AfterFunc(after, s.Resume)
}

// Resume は読み上げを再開する。ユーザーが話している間は、その発話の結果を待つので再開しない。
// 前の発話の振り分けの結果が、次の発話の途中に届くことがあるため。
func (s *Store) Resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.speaking {
		return
	}
	s.resume()
}

// Reset は、接続が切れて話し終わりや書き起こしが届かなくなったときに、話しているかどうかを忘れて再開する。
func (s *Store) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.speaking = false
	s.resume()
}

func (s *Store) resume() {
	s.stopTimer()
	if !s.paused {
		return
	}
	s.paused = false
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Store) stopTimer() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
}

// wait は、止めている間は再開されるまで待つ。ctx が終わったら false を返す。
func (s *Store) wait(ctx context.Context) bool {
	for {
		s.mu.Lock()
		if !s.paused {
			s.mu.Unlock()
			return true
		}
		changed := s.changed
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return false
		case <-changed:
		}
	}
}

// AttachHold は、対象ステージが音声フレームを受け取る前に、止めている間は再開まで待たせる。
// 待っている間に世代が進んだら、そのフレームは捨てたいので、世代のフィルタ（generation.AttachFilter）より前に付ける。
func AttachHold(stage *graph.Stage, store *Store) {
	stage.ReceiveFilters = append(stage.ReceiveFilters, func(ctx context.Context, e types.Event) bool {
		if _, ok := e.(types.EventAudioFrame); !ok {
			return true
		}
		return store.wait(ctx)
	})
}
