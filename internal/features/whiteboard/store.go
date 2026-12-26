package whiteboard

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
)

// Target は同じブロック形式を使う独立した表示先を表す。
type Target struct {
	stateType string
	label     string
	guidance  string
}

var (
	WhiteboardTarget = Target{"whiteboard", "ホワイトボード", "会話に応じた説明・相談結果などを表示します。"}
	WidgetTarget     = Target{"widget", "ウィジェット", "天気・予定など、会話が変わっても表示しておきたい情報を上部の固定枠に表示します。"}
)

type Store struct {
	target      Target
	mu          sync.Mutex
	path        string
	blocks      json.RawMessage
	subscribers map[chan struct{}]struct{}
}

// NewStore は会話履歴とは独立して公開中のボードを復元する。
func NewStore(path string, target Target) (*Store, error) {
	s := &Store{target: target, path: path, blocks: json.RawMessage("[]"), subscribers: make(map[chan struct{}]struct{})}
	if path == "" {
		return s, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var blocks []block
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, err
	}
	s.blocks = raw
	return s, nil
}

func (s *Store) Replace(blocks []block) error {
	raw, err := json.Marshal(blocks)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
			return err
		}
		file, err := os.CreateTemp(filepath.Dir(s.path), ".whiteboard-*")
		if err != nil {
			return err
		}
		defer os.Remove(file.Name())
		_, writeErr := file.Write(raw)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			return err
		}
		if err := os.Rename(file.Name(), s.path); err != nil {
			return err
		}
	}
	s.blocks = raw
	for changed := range s.subscribers {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	return nil
}

func (s *Store) subscribe() (<-chan struct{}, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := make(chan struct{}, 1)
	s.subscribers[changed] = struct{}{}
	return changed, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subscribers, changed)
	}
}

// ScreenSetting は既存の画面状態配信で常に最新のボード全体を送る。
func (s *Store) ScreenSetting() screenupdates.Setting {
	return screenupdates.Setting{
		StateType: s.target.stateType,
		Subscribe: s.subscribe,
		Snapshot: func() map[string]any {
			s.mu.Lock()
			defer s.mu.Unlock()
			return map[string]any{"blocks": s.blocks}
		},
	}
}
