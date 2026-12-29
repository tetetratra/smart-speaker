// Package globalsettings は、全端末共通のユーザー設定の正本を管理する。
// 保存先は既存の各設定ファイルのまま、取得と更新の窓口を一つにまとめる。
package globalsettings

import (
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/tetetratra/smart-speaker/internal/states/statefile"
)

const (
	Light         = "light"
	Dark          = "dark"
	DefaultVolume = "low"
)

var VolumeLevels = []string{"mute", "quiet", "low", "normal", "boost"}

type Paths struct {
	WakeMode string
	Theme    string
	Volume   string
	TTS      string
}

type Store struct {
	mu                                  sync.Mutex
	paths                               Paths
	required                            bool
	theme, volume, tts                  string
	themeSubscribers, volumeSubscribers map[chan struct{}]struct{}
}

// NewStore は保存済みの設定を読み込む。ファイルがなければ既定値から始める。
// 空のパスはファイルを使わない（ゼロ値でも同じ既定値で使える）。
func NewStore(paths Paths) (*Store, error) {
	s := &Store{paths: paths}
	var wake struct {
		Required bool `json:"required"`
	}
	var theme struct {
		Mode string `json:"mode"`
	}
	var volume struct {
		Level string `json:"level"`
	}
	var tts struct {
		Provider string `json:"provider"`
	}
	if err := load(paths.WakeMode, &wake); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("まどろみ設定: %w", err)
	}
	s.required = wake.Required
	if err := load(paths.Theme, &theme); err == nil {
		if !validTheme(theme.Mode) {
			return nil, fmt.Errorf("保存されたテーマが不正です: %q", theme.Mode)
		}
		s.theme = theme.Mode
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("テーマ: %w", err)
	}
	if err := load(paths.Volume, &volume); err == nil {
		if !validVolume(volume.Level) {
			return nil, fmt.Errorf("再生音量: 保存した音量が不正です（%s）: %q", paths.Volume, volume.Level)
		}
		s.volume = volume.Level
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("再生音量: 保存した音量を読めません: %w", err)
	}
	if err := load(paths.TTS, &tts); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("tts: 保存した選択を読めません: %w", err)
	}
	s.tts = tts.Provider
	return s, nil
}

func load(path string, v any) error {
	if path == "" {
		return os.ErrNotExist
	}
	return statefile.ReadJSON(path, v)
}

func save(path string, v any, sync bool) error {
	if path == "" {
		return nil
	}
	return statefile.WriteJSON(path, v, sync)
}

func (s *Store) WakeRequired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.required
}

// SetWakeRequired は設定値だけを更新する。まどろみモードの切替はwakemode.Store.SetRequiredを通し、半覚醒も終了させる。
func (s *Store) SetWakeRequired(required bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := save(s.paths.WakeMode, map[string]bool{"required": required}, true); err != nil {
		return err
	}
	s.required = required
	return nil
}

func validTheme(mode string) bool { return mode == Light || mode == Dark }

func (s *Store) Theme() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.theme == "" {
		return Light
	}
	return s.theme
}

func (s *Store) SetTheme(mode string) error {
	if !validTheme(mode) {
		return fmt.Errorf("modeにはlightかdarkを指定してください")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := save(s.paths.Theme, map[string]string{"mode": mode}, false); err != nil {
		return err
	}
	s.theme = mode
	notify(s.themeSubscribers)
	return nil
}

func (s *Store) SubscribeTheme() (<-chan struct{}, func()) {
	return s.subscribe(&s.themeSubscribers)
}

func (s *Store) Volume() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.volumeLocked()
}

func (s *Store) volumeLocked() string {
	if s.volume == "" {
		return DefaultVolume
	}
	return s.volume
}

func validVolume(level string) bool { return volumeIndex(level) >= 0 }

func volumeIndex(level string) int {
	for i, v := range VolumeLevels {
		if level == v {
			return i
		}
	}
	return -1
}

func (s *Store) SetVolume(level string) (previous string, ok bool) {
	if !validVolume(level) {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	previous = s.volumeLocked()
	s.setVolumeLocked(previous, level)
	return previous, true
}

func (s *Store) StepVolume(delta int) (previous, current string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous = s.volumeLocked()
	current = VolumeLevels[max(0, min(len(VolumeLevels)-1, volumeIndex(previous)+delta))]
	s.setVolumeLocked(previous, current)
	return previous, current
}

func (s *Store) setVolumeLocked(previous, current string) {
	s.volume = current
	if previous == current {
		return
	}
	// 保存に失敗しても、その起動中の音量は変更するという従来の挙動を維持する。
	if err := save(s.paths.Volume, map[string]string{"level": current}, false); err != nil {
		log.Printf("再生音量: 音量を保存できません: %v", err)
	}
	notify(s.volumeSubscribers)
}

func (s *Store) SubscribeVolume() (<-chan struct{}, func()) {
	return s.subscribe(&s.volumeSubscribers)
}

func (s *Store) TTSProvider() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tts
}

// SetTTSProvider はTTSの選択肢を確認した呼び出し元から、選択したIDだけを受け取る。
// 保存できなくても、その起動中の選択は変更する。
func (s *Store) SetTTSProvider(provider string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tts = provider
	if err := save(s.paths.TTS, map[string]string{"provider": provider}, false); err != nil {
		log.Printf("tts: 選択を保存できません: %v", err)
	}
}

// 購読後に最新値を読めばその間の変更も取りこぼさない。通知が重なった場合はまとめる。
func (s *Store) subscribe(subscribers *map[chan struct{}]struct{}) (<-chan struct{}, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if *subscribers == nil {
		*subscribers = make(map[chan struct{}]struct{})
	}
	ch := make(chan struct{}, 1)
	(*subscribers)[ch] = struct{}{}
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(*subscribers, ch)
	}
}

func notify(subscribers map[chan struct{}]struct{}) {
	for ch := range subscribers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
