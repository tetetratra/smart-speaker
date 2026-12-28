package generation

import (
	"sync"

	types "github.com/tetetratra/smart-speaker/internal/types"
)

// Store は現在の会話世代idの正本です。
type Store struct {
	mu      sync.RWMutex
	current types.GenerationID
	changed chan struct{}
}

func NewStore() *Store {
	return &Store{}
}

// Next は新しい世代を始め、その世代idを返します。
func (s *Store) Next() types.GenerationID {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.changed != nil {
		close(s.changed)
		s.changed = nil
	}
	s.current++
	return s.current
}

func (s *Store) Current() types.GenerationID {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

func (s *Store) IsCurrent(id types.GenerationID) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return id == s.current
}

// Done は指定した世代が終わった時に閉じる。既に古い場合は閉じたチャネルを返す。
func (s *Store) Done(id types.GenerationID) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != s.current {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	if s.changed == nil {
		s.changed = make(chan struct{})
	}
	return s.changed
}
