package conversationhistory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	types "github.com/tetetratra/smart-speaker/internal/types"
)

const (
	initialVersion  = 1
	archivedVersion = 2
	mediaVersion    = 3
	// ChunkGap は新しい会話と、メモリ化する会話の塊を分ける同じ境目。
	ChunkGap = 30 * time.Minute
)

// Store は会話履歴の正本です。記録係（conversationrecorder）が記録し、再接続時の文脈の復元と古い履歴のメモリ化に使います。
// 履歴は一つのファイルに保存します。
// 通常の応答・画面・メモリ化には未アーカイブの記録だけを渡します。本文の省略はモデル向けの読み出しで行います。
type Store struct {
	mu           sync.RWMutex
	path         string
	records      []storedRecord
	currentStart int // 今の会話の先頭位置。保存するのは位置ではなく記録ID。
	subscribers  map[chan struct{}]func(types.ConversationInput) bool
	firstActive  int // 先頭のアーカイブ済み記録を通常の読み出しで走査しないための位置。
}

type filePayload struct {
	Version        int            `json:"version"`
	Records        []storedRecord `json:"records"`
	CurrentStartID string         `json:"current_conversation_start_id,omitempty"`
}

type storedRecord struct {
	Input    types.ConversationInput `json:"input"`
	Archived bool                    `json:"archived,omitempty"`
}

// NewStore は path の履歴を読み込む。ファイルがなければ空の履歴から始める。
func NewStore(path string) (*Store, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Store{path: path}, nil
	}
	if err != nil {
		return nil, err
	}
	disk, err := readHistory(raw)
	if err != nil {
		return nil, fmt.Errorf("会話履歴の読み込み %s: %w", path, err)
	}
	store := &Store{path: path, records: disk.Records}
	store.advanceFirstActive()
	store.currentStart = store.firstActive
	for i := store.firstActive; i < len(store.records); i++ {
		if disk.CurrentStartID != "" {
			if store.records[i].Input.ID == disk.CurrentStartID {
				store.currentStart = i
				break
			}
		} else if i > store.firstActive && store.records[i].Input.CreatedAt.Sub(store.records[i-1].Input.CreatedAt) >= ChunkGap {
			store.currentStart = i
		}
	}
	return store, nil
}

func (s *Store) advanceFirstActive() {
	for s.firstActive < len(s.records) && s.records[s.firstActive].Archived {
		s.firstActive++
	}
}

// Snapshot は通常の応答・画面・メモリ化に使う、退避前の履歴だけを返す。
func (s *Store) Snapshot() []types.ConversationInput {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotLocked()
}

func (s *Store) snapshotLocked() []types.ConversationInput {
	out := make([]types.ConversationInput, 0, len(s.records)-s.firstActive)
	for _, rec := range s.records[s.firstActive:] {
		if !rec.Archived {
			out = append(out, rec.Input)
		}
	}
	return out
}

// ConversationSnapshot は過去と今回を同じ読み出し時点から返す。
func (s *Store) ConversationSnapshot() (records []types.ConversationInput, pastCount int, currentStartID string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.conversationSnapshotLocked()
}

// ModelConversationSnapshot はモデルに渡す履歴を返す。現在の会話の開始時点で6時間以上経過した過去の記録だけ、見出しだけ残す指定を
// 読み出したコピーに適用する。保存済みの記録・画面・履歴検索には影響させない。
func (s *Store) ModelConversationSnapshot() (records []types.ConversationInput, pastCount int, currentStartID string) {
	return s.modelConversationSnapshot(nil)
}

// ModelConversationSnapshotForInput は未保存の今回の入力が作る会話境界を考慮し、
// モデルが入力を処理する前に過去分を同じ境界判定で確定した読み出しを返す。保存状態は変更しない。
func (s *Store) ModelConversationSnapshotForInput(input types.ConversationInput) (records []types.ConversationInput, pastCount int, currentStartID string) {
	return s.modelConversationSnapshot(&input)
}

func (s *Store) modelConversationSnapshot(input *types.ConversationInput) (records []types.ConversationInput, pastCount int, currentStartID string) {
	s.mu.RLock()
	records, pastCount, currentStartID = s.conversationSnapshotLocked()
	// 呼び出すたびに現在時刻で判定すると、過去の本文が1件ずつ消え、
	// 同じ会話の途中でも以降のプロンプトキャッシュが無効になる。
	// 既存の会話境界の時刻で、省略対象を次の会話まで固定する。
	var conversationStart time.Time
	if s.currentStart < len(s.records) {
		conversationStart = s.records[s.currentStart].Input.CreatedAt
	}
	if input != nil && s.startsNewConversationLocked(*input) {
		pastCount = len(records)
		currentStartID = input.ID
		conversationStart = input.CreatedAt
	}
	s.mu.RUnlock()
	omitPastDetails(records[:pastCount], conversationStart)
	for i := range records {
		// ツールの応答で渡した画像は、次の依頼では参照だけを渡す。本文の会話履歴は従来どおり残す。
		if media, ok := records[i].Record.(types.ConversationMediaRecord); ok && records[i].ModelAlreadyKnows {
			records[i].Record = types.ConversationRecord{Text: media.ReferenceText()}
		}
	}
	return
}

// startsNewConversationLocked は保存時と、未保存の入力に対するモデル向け読み出しで共通に使う。
func (s *Store) startsNewConversationLocked(input types.ConversationInput) bool {
	return s.currentStart < len(s.records) && startsConversation(input) && input.CreatedAt.Sub(s.lastConversationActivity()) >= ChunkGap
}

func (s *Store) conversationSnapshotLocked() (records []types.ConversationInput, pastCount int, currentStartID string) {
	records = s.snapshotLocked()
	for i := s.firstActive; i < s.currentStart; i++ {
		if !s.records[i].Archived {
			pastCount++
		}
	}
	if s.currentStart < len(s.records) {
		currentStartID = s.records[s.currentStart].Input.ID
	}
	return
}

// Append は記録を末尾に足す。
func (s *Store) Append(input types.ConversationInput) error {
	_, err := s.AppendToConversation(input)
	return err
}

// AppendToConversation は次の会話が始まったときだけ、前の会話を確定する。
func (s *Store) AppendToConversation(input types.ConversationInput) (currentStartID string, err error) {
	if input.Record == nil {
		return "", errors.New("会話履歴に保存する記録がありません")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentStart < len(s.records) {
		current := s.records[s.currentStart]
		currentStartID = current.Input.ID
		if s.startsNewConversationLocked(input) {
			s.currentStart = len(s.records)
			currentStartID = input.ID
		}
	} else {
		currentStartID = input.ID
	}
	s.records = append(s.records, storedRecord{Input: input})
	err = s.saveLocked(s.records)
	for ch, matches := range s.subscribers {
		if !matches(input) {
			continue
		}
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	return currentStartID, err
}

// omitPastDetails は過去の会話のモデル向けコピーのうち、見出しだけ渡す指定があり、会話開始時に記録から6時間以上経過している行の詳細を空にする。
func omitPastDetails(records []types.ConversationInput, conversationStart time.Time) {
	for i := range records {
		input := &records[i]
		if !input.RetainTitleOnly || conversationStart.Sub(input.CreatedAt) < 6*time.Hour {
			continue
		}
		switch record := input.Record.(type) {
		case types.ConversationRecord:
			input.Record = types.ConversationRecord{}
		case types.ConversationMediaRecord:
			input.Record = types.ConversationRecord{Text: record.ReferenceText()}
		}
		input.Error = ""
	}
}

// saveLocked は画像の実体を除く全記録を、アーカイブ状態と一緒に置き換える。
func (s *Store) saveLocked(records []storedRecord) error {
	startID := ""
	if s.currentStart < len(records) && !records[s.currentStart].Archived {
		startID = records[s.currentStart].Input.ID
	}
	raw, err := json.Marshal(filePayload{Version: mediaVersion, Records: records, CurrentStartID: startID})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmpPath := s.path + ".tmp"
	if err := os.WriteFile(tmpPath, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// Subscribe は条件に合う記録が追加されたことを通知する。
// 条件は記録の内容だけを参照する。購読側は通知後に現在値を読み直す。
func (s *Store) Subscribe(matches func(types.ConversationInput) bool) (<-chan struct{}, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan struct{}, 1)
	if s.subscribers == nil {
		s.subscribers = make(map[chan struct{}]func(types.ConversationInput) bool)
	}
	s.subscribers[ch] = matches
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subscribers, ch)
	}
}
