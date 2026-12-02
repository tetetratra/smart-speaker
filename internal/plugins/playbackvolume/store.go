package playbackvolume

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// Levelsは小さい順の音量の段階。倍率は画面側で音声に掛ける。
var Levels = []string{"mute", "quiet", "low", "normal", "boost"}

// Defaultは保存した音量がないときの音量。画面の既定値と揃える。
const Default = "low"

// Storeは接続中の全端末で共通の再生音量を持つ。ゼロ値で既定の音量になり、ファイルには保存しない。
// NewStoreで作ると変更のたびにファイルへ保存し、再起動後も引き継ぐ。
type Store struct {
	mu          sync.Mutex
	path        string
	level       string
	subscribers map[chan struct{}]struct{}
}

// NewStoreはpathに保存された音量を読み込んだStoreを作る。ファイルが無ければ既定の音量から始める。
func NewStore(path string) (*Store, error) {
	store := &Store{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("再生音量: 保存した音量を読めません: %w", err)
	}
	var saved struct {
		Level string `json:"level"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return nil, fmt.Errorf("再生音量: 保存した音量を解釈できません（%s）: %w", path, err)
	}
	if !Valid(saved.Level) {
		return nil, fmt.Errorf("再生音量: 保存した音量が不正です（%s）: %q", path, saved.Level)
	}
	store.level = saved.Level
	return store, nil
}

// Valid は level が音量の段階として正しいかを返す。
func Valid(level string) bool {
	return indexOf(level) >= 0
}

func (s *Store) Level() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.levelLocked()
}

// Setは音量を変え、変更前の音量を返す。段階として正しくない値は受け付けない。
func (s *Store) Set(level string) (previous string, ok bool) {
	if !Valid(level) {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous = s.levelLocked()
	s.level = level
	if previous != level {
		s.changedLocked()
	}
	return previous, true
}

// Stepは現在の音量からdelta段階だけ動かし、変更前後の音量を返す。端では止まる。
func (s *Store) Step(delta int) (previous, current string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous = s.levelLocked()
	i := max(0, min(len(Levels)-1, indexOf(previous)+delta))
	s.level = Levels[i]
	if previous != s.level {
		s.changedLocked()
	}
	return previous, s.level
}

// Subscribeは音量の変更を通知する。購読後にLevelを読むことで初期取得中の変更も取りこぼさない。
// 通知が重なった場合はまとめ、受信側で最新の音量を取得する。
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

func (s *Store) levelLocked() string {
	if s.level == "" {
		return Default
	}
	return s.level
}

// changedLockedは変わった音量を保存し、購読している画面に知らせる。
// ファイルへ保存できなくても、メモリ上の音量は変えたままにする（音量の変更は止めない）。
func (s *Store) changedLocked() {
	if err := s.saveLocked(); err != nil {
		log.Printf("再生音量: 音量を保存できません: %v", err)
	}
	s.notifyLocked()
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(map[string]string{"level": s.level}, "", "  ")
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

func (s *Store) notifyLocked() {
	for changed := range s.subscribers {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
}

func indexOf(level string) int {
	for i, l := range Levels {
		if l == level {
			return i
		}
	}
	return -1
}
