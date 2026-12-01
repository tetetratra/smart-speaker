package userlocation

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Record は直近に受け取った場所とサーバーでの更新日時を表す。
type Record struct {
	Place     string    `json:"place"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Store は現在地を保持する。path があれば更新のたびにファイルへ保存し、再起動後も引き継ぐ。
// ゼロ値ではファイルに保存せず、現在地は未設定となる。
type Store struct {
	mu      sync.RWMutex
	path    string
	current *Record
}

// NewStore は path に保存された現在地を読み込んだ Store を作る。ファイルが無ければ未設定から始める。
func NewStore(path string) (*Store, error) {
	store := &Store{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("位置情報: 保存した現在地を読めません: %w", err)
	}
	if err := json.Unmarshal(data, &store.current); err != nil {
		return nil, fmt.Errorf("位置情報: 保存した現在地を解釈できません（%s）: %w", path, err)
	}
	return store, nil
}

// Update は現在地を place にし、更新後の値と更新前の値（未設定なら nil）を返す。
// ファイルへ保存できなくても、メモリ上の現在地は更新する（位置情報の受け取りは止めない）。
func (s *Store) Update(place string) (current Record, previous *Record) {
	s.mu.Lock()
	defer s.mu.Unlock()

	previous = s.current
	current = Record{Place: place, UpdatedAt: time.Now()}
	s.current = &current
	if err := s.saveLocked(); err != nil {
		log.Printf("位置情報: 現在地を保存できません: %v", err)
	}
	return current, previous
}

func (s *Store) Snapshot() *Record {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.current == nil {
		return nil
	}
	record := *s.current
	return &record
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(s.current, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
