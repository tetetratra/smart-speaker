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
	WhiteboardTarget = Target{"whiteboard", "ホワイトボード", "会話中の説明や相談結果を画面で補うための表示領域です。文章・表・図・数式などを画面で見せると理解しやすくなる場合は、ユーザーから表示を明示的に頼まれていなくても積極的に活用してください。毎回の会話で更新する必要はありません。"}
	WidgetTarget     = Target{"widget", "ウィジェット", "天気・予定・ニュースなど、会話が変わっても表示しておきたい情報を上部の固定枠に表示します。原則として現在の内容を維持してください。定期実行の指示に従って更新する場合か、ユーザーがウィジェットの内容の更新を明示的に頼んだ場合だけ呼び出してください。通常の会話や相談の回答のためには更新せず、ホワイトボードを使ってください。"}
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
