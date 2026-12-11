// Package wakemode はまどろみモードの保存と、タップ後の半覚醒状態を管理する。
package wakemode

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DefaultConversationTimeoutは、最後の会話からまどろみに戻るまでの時間。
const DefaultConversationTimeout = 3 * time.Minute

// Settingsは半覚醒の継続時間。数えるのは会話の時計（conversationclock）で、ここでは長さだけを持つ。通常はDefaultSettingsを使う。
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
	Awake bool `json:"awake"`
}

// Gatedは、ユーザーの音声入力を受け付けないまどろみ状態か。
func (s Snapshot) Gated() bool { return s.Required && !s.Awake }

type Store struct {
	mu          sync.Mutex
	path        string
	config      Config
	awake       bool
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

func (s *Store) snapshotLocked() Snapshot {
	return Snapshot{Config: s.config, Awake: s.config.Required && s.awake}
}
func (s *Store) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

// SetRequiredはまどろみモードを切り替えて保存する。切り替えると半覚醒状態は終わる。
func (s *Store) SetRequired(required bool) (Snapshot, error) {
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
	s.awake = false
	s.notifyLocked()
	return s.snapshotLocked(), nil
}

// Wakeはタップや外部API、リマインダーからの話しかけで半覚醒にする。通常モードでは何もしない。
// まどろみに戻すのは会話の時計で、realtime が半覚醒になったことに気づいて時計を進める。
func (s *Store) Wake() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config.Required && !s.awake {
		s.awake = true
		s.notifyLocked()
	}
	return s.snapshotLocked()
}

// Dozeは半覚醒を終えて、まどろみに戻す。半覚醒でなければ何もしない。
func (s *Store) Doze() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.awake {
		s.awake = false
		s.notifyLocked()
	}
}

// DozeAction は、最後の会話から半覚醒の継続時間だけたったら、まどろみに戻す処理。会話の時計（conversationclock）から呼ばれる。
type DozeAction struct{ Store *Store }

func (a DozeAction) After() time.Duration    { return a.Store.config.ConversationTimeout }
func (a DozeAction) Run(ctx context.Context) { a.Store.Doze() }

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
