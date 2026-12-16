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

const currentVersion = 2

// Store は会話履歴の正本です。記録係（conversationrecorder）が記録し、再接続時の文脈の復元と古い履歴のメモリ化に使います。
// 通常はメモリ化前の記録だけを読み込み、過去の原本は明示的に参照するときだけ読みます。
type Store struct {
	mu      sync.RWMutex
	path    string
	records []types.ConversationRecord
	archive string
}

type filePayload struct {
	Version int                        `json:"version"`
	Records []types.ConversationRecord `json:"records"`
	Archive string                     `json:"archive,omitempty"` // 直前に退避した塊のハッシュ。古い履歴（v1）にはない。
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
	payload, err := decodePayload(raw)
	if err != nil {
		return nil, fmt.Errorf("会話履歴の読み込み %s: %w", path, err)
	}
	return &Store{path: path, records: payload.Records, archive: payload.Archive}, nil
}

func decodePayload(raw []byte) (filePayload, error) {
	var payload filePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return payload, err
	}
	if payload.Version != 1 && payload.Version != currentVersion {
		return payload, fmt.Errorf("会話履歴の形式に未対応です: version %d", payload.Version)
	}
	return payload, nil
}

// Snapshot は通常の応答・画面・メモリ化に使う、退避前の履歴だけを返す。
func (s *Store) Snapshot() []types.ConversationRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotLocked()
}

func (s *Store) snapshotLocked() []types.ConversationRecord {
	out := make([]types.ConversationRecord, len(s.records))
	for i, rec := range s.records {
		out[i] = cloneRecord(rec)
	}
	return out
}

func cloneRecord(record types.ConversationRecord) types.ConversationRecord {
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

// Append は記録を末尾に足す。記録は足すだけで、あとから書き換えない。
func (s *Store) Append(record types.ConversationRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, cloneRecord(record))
	return s.saveLocked(s.records, s.archive)
}

// saveLocked は通常の履歴と退避先を一緒に置き換える。
// 退避後は、参照を知らない旧版が上書きしないようにバージョンを上げる。
func (s *Store) saveLocked(records []types.ConversationRecord, archive string) error {
	version := currentVersion
	if archive == "" {
		version = 1
	}
	raw, err := json.Marshal(filePayload{Version: version, Records: records, Archive: archive})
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
