// Package theme は画面の色（ライト・ダーク）の保存と、画面への通知を扱う。
// 値は全画面で共通の1つだけで、OS の設定には連動しない。
package theme

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const (
	Light = "light"
	Dark  = "dark"
)

// Validは、指定できるテーマか。
func Valid(mode string) bool { return mode == Light || mode == Dark }

type Store struct {
	mu          sync.Mutex
	path        string
	mode        string
	subscribers map[chan struct{}]struct{}
}

// NewStoreは保存済みのテーマを読み込む。保存がなければライトにする。
func NewStore(path string) (*Store, error) {
	s := &Store{path: path, mode: Light}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var saved struct {
		Mode string `json:"mode"`
	}
	if err = json.Unmarshal(data, &saved); err != nil {
		return nil, err
	}
	if !Valid(saved.Mode) {
		return nil, fmt.Errorf("保存されたテーマが不正です: %q", saved.Mode)
	}
	s.mode = saved.Mode
	return s, nil
}

func (s *Store) Mode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode
}

// SetModeはテーマを切り替えて保存し、購読している画面に知らせる。
func (s *Store) SetMode(mode string) error {
	if !Valid(mode) {
		return fmt.Errorf("modeにはlightかdarkを指定してください")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(map[string]string{"mode": mode}, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(s.path), ".theme-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), s.path); err != nil {
		return err
	}
	s.mode = mode
	for changed := range s.subscribers {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	return nil
}

// Subscribeは変更を通知する。購読後にModeを読めば、その間の変更も取りこぼさない。
// 通知が重なった場合はまとめ、受信側で最新の値を読む。
func (s *Store) Subscribe() (<-chan struct{}, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.subscribers == nil {
		s.subscribers = make(map[chan struct{}]struct{})
	}
	changed := make(chan struct{}, 1)
	s.subscribers[changed] = struct{}{}
	return changed, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subscribers, changed)
	}
}
