package conversationhistory

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	types "github.com/tetetratra/smart-speaker/internal/types"
)

const (
	initialVersion  = 1
	archivedVersion = 2
	// ChunkGap は新しい会話と、メモリ化する会話の塊を分ける同じ境目。
	ChunkGap = 30 * time.Minute
)

// Store は会話履歴の正本です。記録係（conversationrecorder）が記録し、再接続時の文脈の復元と古い履歴のメモリ化に使います。
// 履歴は一つのファイルに保存します。
// 通常の応答・画面・メモリ化には未アーカイブの記録だけを渡します。
type Store struct {
	mu           sync.RWMutex
	path         string
	version      int
	records      []storedRecord
	currentStart int // 今の会話の先頭位置。保存するのは位置ではなく記録ID。
	firstActive  int // 先頭のアーカイブ済み記録を通常の読み出しで走査しないための位置。
}

type filePayload struct {
	Version        int            `json:"version"`
	Records        []storedRecord `json:"records"`
	CurrentStartID string         `json:"current_conversation_start_id,omitempty"`
}

type storedRecord struct {
	types.ConversationRecord
	*types.ConversationFlags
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
	store.currentStart = store.firstActive
	for i := store.firstActive; i < len(store.records); i++ {
		if disk.CurrentStartID != "" {
			if store.records[i].ID == disk.CurrentStartID {
				store.currentStart = i
				break
			}
		} else if i > store.firstActive && store.records[i].CreatedAt.Sub(store.records[i-1].CreatedAt) >= ChunkGap {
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

// ConversationSnapshotWithFlags は画面とメモリ化が使うフラグも、同じ履歴の読み出しに含める。
func (s *Store) ConversationSnapshotWithFlags() (records []types.ConversationRecord, pastCount int, currentStartID string, flags map[string]types.ConversationFlags) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	records, pastCount, currentStartID = s.conversationSnapshotLocked()
	flags = make(map[string]types.ConversationFlags)
	for _, r := range s.records[s.firstActive:] {
		if !r.Archived && r.ConversationFlags != nil {
			flags[r.ID] = *r.ConversationFlags
		}
	}
	return
}

// ConversationSnapshot は過去と今回を同じ読み出し時点から返す。
func (s *Store) ConversationSnapshot() (records []types.ConversationRecord, pastCount int, currentStartID string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.conversationSnapshotLocked()
}

func (s *Store) conversationSnapshotLocked() (records []types.ConversationRecord, pastCount int, currentStartID string) {
	records = s.snapshotLocked()
	for i := s.firstActive; i < s.currentStart; i++ {
		if !s.records[i].Archived {
			pastCount++
		}
	}
	if s.currentStart < len(s.records) {
		currentStartID = s.records[s.currentStart].ID
	}
	return
}

// Append は記録を末尾に足す。
func (s *Store) Append(record types.ConversationRecord) error {
	_, err := s.appendRecord(record, nil)
	return err
}

// AppendToConversation は次の会話が始まったときだけ、前の会話を確定する。
func (s *Store) AppendToConversation(input types.ConversationInput) (currentStartID string, err error) {
	return s.appendRecord(input.Record, &input.ConversationFlags)
}

func (s *Store) appendRecord(record types.ConversationRecord, flags *types.ConversationFlags) (currentStartID string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentStart < len(s.records) {
		current := s.records[s.currentStart]
		currentStartID = current.ID
		if startsConversation(record, flags != nil && flags.ModelShouldRespond) && record.CreatedAt.Sub(s.lastConversationActivity()) >= ChunkGap {
			kept := pastConversation(s.records[s.currentStart:])
			s.records = append(slices.Clone(s.records[:s.currentStart]), kept...)
			s.currentStart = len(s.records)
			currentStartID = record.ID
		}
	} else {
		currentStartID = record.ID
	}
	s.records = append(s.records, storedRecord{ConversationRecord: cloneRecord(record), ConversationFlags: flags})
	return currentStartID, s.saveLocked(s.records, s.version)
}

// pastConversation は、通知とツールの詳細を省き、読み上げ済みの発話と重複するbrain記録を落とす。
// 再生できなかった回答・外部宛て・過去の出どころ不明の発話は別の記録で代用しない。
func pastConversation(records []storedRecord) []storedRecord {
	spoken := map[string]*strings.Builder{}
	for _, record := range records {
		if record.Role != types.RoleAgent || record.ResponseAuthor != types.ResponseAuthorBrain {
			continue
		}
		replyID, _ := record.Metadata[types.BrainReplyIDMetadataKey].(string)
		if replyID == "" {
			continue
		}
		if spoken[replyID] == nil {
			spoken[replyID] = new(strings.Builder)
		}
		spoken[replyID].WriteString(record.Text)
	}
	normalize := func(text string) string { return strings.Join(strings.Fields(text), "") }
	kept := slices.DeleteFunc(slices.Clone(records), func(record storedRecord) bool {
		delivery := spoken[record.ID]
		if record.Role != types.RoleBackground || record.Source != types.BrainSource || record.Recipient != "" || record.Error != "" || delivery == nil {
			return false
		}
		text := normalize(record.Text)
		return text != "" && text == normalize(delivery.String())
	})
	for i := range kept {
		record := &kept[i]
		// 本文を残す発言などは変更しない。詳細を落とす記録には、発行元が作った見出しだけを残す。
		if record.ConversationFlags == nil || !record.RetainTitleOnly {
			continue
		}
		record.Text = record.Title
		record.Reference, record.Arguments, record.Output = "", "", ""
		flags := *record.ConversationFlags
		flags.RetainTitleOnly = false
		record.ConversationFlags = &flags
		if record.Error != "" {
			record.Error = "詳細は省略"
		}
	}
	return kept
}

// saveLocked は画像の実体を除く全記録を、アーカイブ状態と一緒に置き換える。
func (s *Store) saveLocked(records []storedRecord, version int) error {
	startID := ""
	if s.currentStart < len(records) && !records[s.currentStart].Archived {
		startID = records[s.currentStart].ID
	}
	raw, err := json.Marshal(filePayload{Version: version, Records: records, CurrentStartID: startID})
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
