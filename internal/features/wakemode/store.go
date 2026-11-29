// Package wakemode はまどろみモードの保存と、タップ後の半覚醒状態を管理する。
package wakemode

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DefaultConversationTimeoutは、最後の会話からまどろみに戻るまでの時間。
const DefaultConversationTimeout = time.Minute

// Settingsは半覚醒の継続時間。通常はDefaultSettingsを使う。
type Settings struct {
	ConversationTimeout time.Duration `json:"-"`
}

func DefaultSettings() Settings {
	return Settings{ConversationTimeout: DefaultConversationTimeout}
}

// Configはまどろみモードの設定。保存するのはRequiredだけ。
type Config struct {
	Required bool `json:"required"`
	Settings
}

type Snapshot struct {
	Config
	// Awakeは通常どおり会話できる半覚醒状態。保存しない。
	Awake      bool       `json:"awake"`
	AwakeUntil *time.Time `json:"awake_until,omitempty"`
}

// Gatedは、ユーザーの音声入力を受け付けないまどろみ状態か。
func (s Snapshot) Gated() bool { return s.Required && !s.Awake }

type Store struct {
	mu          sync.Mutex
	path        string
	config      Config
	awakeUntil  time.Time
	subscribers map[chan struct{}]struct{}
}

// NewStoreは保存済みのまどろみモードを読み込む。
func NewStore(path string, settings Settings) (*Store, error) {
	if settings.ConversationTimeout <= 0 {
		return nil, fmt.Errorf("半覚醒の継続時間は0より大きい値を指定してください")
	}
	s := &Store{path: path, config: Config{Settings: settings}}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err == nil {
		// 以前は言葉やしきい値も保存していたが、現在はまどろみモードだけを読み込む。
		var saved struct {
			Required bool `json:"required"`
		}
		if err = json.Unmarshal(data, &saved); err != nil {
			return nil, err
		}
		s.config.Required = saved.Required
	}
	return s, nil
}

func (s *Store) snapshotLocked(now time.Time) Snapshot {
	snapshot := Snapshot{Config: s.config}
	if s.config.Required && now.Before(s.awakeUntil) {
		until := s.awakeUntil
		snapshot.Awake = true
		snapshot.AwakeUntil = &until
	}
	return snapshot
}
func (s *Store) Snapshot(now time.Time) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked(now)
}

// SetRequiredはまどろみモードを切り替えて保存する。切り替えると半覚醒状態は終わる。
func (s *Store) SetRequired(required bool, now time.Time) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return Snapshot{}, err
	}
	data, err := json.MarshalIndent(map[string]bool{"required": required}, "", "  ")
	if err != nil {
		return Snapshot{}, err
	}
	file, err := os.CreateTemp(filepath.Dir(s.path), ".wake-mode-*")
	if err != nil {
		return Snapshot{}, err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return Snapshot{}, err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return Snapshot{}, err
	}
	if err = file.Close(); err != nil {
		return Snapshot{}, err
	}
	if err = os.Rename(file.Name(), s.path); err != nil {
		return Snapshot{}, err
	}
	s.config.Required = required
	s.awakeUntil = time.Time{}
	s.notifyLocked()
	return s.snapshotLocked(now), nil
}

// Wakeはタップや外部APIで半覚醒にする。通常モードでは何もしない。
func (s *Store) Wake(now time.Time) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config.Required {
		s.awakeUntil = now.Add(s.config.ConversationTimeout)
		s.notifyLocked()
	}
	return s.snapshotLocked(now)
}

// Touchは半覚醒中の会話で、まどろみに戻る時間を数え直す。まどろみ中は再開しない。
func (s *Store) Touch(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config.Required && now.Before(s.awakeUntil) {
		s.awakeUntil = now.Add(s.config.ConversationTimeout)
		s.notifyLocked()
	}
}

// Subscribeは状態の変更を通知する。購読後にSnapshotを読むことで初期取得中の変更も取りこぼさない。
// 通知が重なった場合はまとめ、受信側で最新の状態を取得する。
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

func (s *Store) notifyLocked() {
	for changed := range s.subscribers {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
}
