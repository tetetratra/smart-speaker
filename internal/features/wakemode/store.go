// Package wakemode は、グローバル設定のまどろみモードと半覚醒状態を組み合わせて管理する。
package wakemode

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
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
	settings    *globalsettings.Store
	duration    Settings
	awake       bool
	subscribers map[chan struct{}]struct{}
}

// NewStoreは半覚醒状態を初期化する。Requiredの正本はグローバル設定が持つ。
func NewStore(settings *globalsettings.Store, duration Settings) (*Store, error) {
	if duration.ConversationTimeout <= 0 {
		return nil, fmt.Errorf("半覚醒の継続時間は0より大きい値を指定してください")
	}
	return &Store{settings: settings, duration: duration}, nil
}

func (s *Store) snapshotLocked() Snapshot {
	required := s.settings.WakeRequired()
	return Snapshot{Config: Config{Required: required, Settings: s.duration}, Awake: required && s.awake}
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
	if err := s.settings.SetWakeRequired(required); err != nil {
		return Snapshot{}, err
	}
	s.awake = false
	s.notifyLocked()
	return s.snapshotLocked(), nil
}

// Wakeはタップや外部API、リマインダーからの話しかけで半覚醒にする。通常モードでは何もしない。
// まどろみに戻すのは会話の時計で、realtime が半覚醒になったことに気づいて時計を進める。
func (s *Store) Wake() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settings.WakeRequired() && !s.awake {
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

func (a DozeAction) After() time.Duration    { return a.Store.duration.ConversationTimeout }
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
