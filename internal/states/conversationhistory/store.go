package conversationhistory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	types "github.com/tetetratra/smart-speaker/internal/types"
)

const (
	initialVersion  = 1
	archivedVersion = 2
)

// Store は会話履歴の正本です。記録係（conversationrecorder）が記録し、再接続時の文脈の復元と古い履歴のメモリ化に使います。
// 原本は一つのファイルに残し、通常の応答・画面・メモリ化には未アーカイブの記録だけを渡します。
type Store struct {
	mu          sync.RWMutex
	path        string
	version     int
	records     []storedRecord
	firstActive int // 先頭のアーカイブ済み記録を通常の読み出しで走査しないための位置。
}

type filePayload struct {
	Version int            `json:"version"`
	Records []storedRecord `json:"records"`
}

type storedRecord struct {
	types.ConversationRecord
	Archived bool `json:"archived,omitempty"`
}

// NewStore は path の履歴を読み込む。ファイルがなければ空の履歴から始める。
func NewStore(path string) (*Store, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Store{path: path, version: initialVersion}, nil
	}
	if err != nil {
		return nil, err
	}
	var disk struct {
		filePayload
		SegmentPointer string `json:"archive"` // 分割保存していた旧ドラフトの参照。読み飛ばすと原本を失う。
	}
	if err := json.Unmarshal(raw, &disk); err != nil {
		return nil, fmt.Errorf("会話履歴の読み込み %s: %w", path, err)
	}
	if disk.SegmentPointer != "" {
		return nil, fmt.Errorf("会話履歴の分割保存形式には対応していません: %s", path)
	}
	if disk.Version != initialVersion && disk.Version != archivedVersion {
		return nil, fmt.Errorf("会話履歴の形式に未対応です: version %d", disk.Version)
	}
	store := &Store{path: path, version: disk.Version, records: disk.Records}
	store.advanceFirstActive()
	return store, nil
}

func (s *Store) advanceFirstActive() {
	for s.firstActive < len(s.records) && s.records[s.firstActive].Archived {
		s.firstActive++
	}
}

// Snapshot は通常の応答・画面・メモリ化に使う、退避前の履歴だけを返す。
func (s *Store) Snapshot() []types.ConversationRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotLocked()
}

func (s *Store) snapshotLocked() []types.ConversationRecord {
	out := make([]types.ConversationRecord, 0, len(s.records)-s.firstActive)
	for _, rec := range s.records[s.firstActive:] {
		if !rec.Archived {
			out = append(out, cloneRecord(rec.ConversationRecord))
		}
	}
	return out
}

func cloneRecord(record types.ConversationRecord) types.ConversationRecord {
	record.ModelAlreadyKnows = cloneFlag(record.ModelAlreadyKnows)
	record.ModelShouldRespond = cloneFlag(record.ModelShouldRespond)
	record.UserAlreadyKnows = cloneFlag(record.UserAlreadyKnows)
	record.Subscribable = cloneFlag(record.Subscribable)
	record.RealtimeContext = cloneFlag(record.RealtimeContext)
	record.Images = append([]types.ConversationImage(nil), record.Images...)
	if record.Metadata != nil {
		metadata := make(map[string]any, len(record.Metadata))
		for key, value := range record.Metadata {
			metadata[key] = value
		}
		record.Metadata = metadata
	}
	return record
}

func cloneFlag(flag *bool) *bool {
	if flag == nil {
		return nil
	}
	value := *flag
	return &value
}

// Append は記録を末尾に足す。記録は足すだけで、あとから書き換えない。
func (s *Store) Append(record types.ConversationRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, storedRecord{ConversationRecord: cloneRecord(record)})
	return s.saveLocked(s.records, s.version)
}

// saveLocked は画像の実体を除く全記録を、アーカイブ状態と一緒に置き換える。
func (s *Store) saveLocked(records []storedRecord, version int) error {
	raw, err := json.Marshal(filePayload{Version: version, Records: records})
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
