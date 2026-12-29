package brain

import (
	"sync"

	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
)

// ActivityStore は実行中の頭脳AI依頼の状態を持つ。再起動で消え、履歴には保存しない。
type ActivityStore struct {
	mu          sync.Mutex
	active      int
	subscribers map[chan struct{}]struct{}
}

// begin は依頼全体を数える。ツールや途中応答を挟んでも、think が戻るまでは処理中。
func (s *ActivityStore) begin() func() {
	if s == nil {
		return func() {}
	}
	s.mu.Lock()
	s.active++
	if s.active == 1 {
		s.notifyLocked()
	}
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.active--
		if s.active == 0 {
			s.notifyLocked()
		}
	}
}

func (s *ActivityStore) notifyLocked() {
	for ch := range s.subscribers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *ActivityStore) subscribe() (<-chan struct{}, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subscribers == nil {
		s.subscribers = make(map[chan struct{}]struct{})
	}
	ch := make(chan struct{}, 1)
	s.subscribers[ch] = struct{}{}
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subscribers, ch)
	}
}

func (s *ActivityStore) processing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active > 0
}

// ScreenSetting は接続時と変更時に現在の処理状態を共通の画面配信へ渡す。
func (s *ActivityStore) ScreenSetting() screenupdates.Setting {
	return screenupdates.Setting{
		StateType: "brain_activity",
		Subscribe: s.subscribe,
		Snapshot:  func() map[string]any { return map[string]any{"processing": s.processing()} },
	}
}
