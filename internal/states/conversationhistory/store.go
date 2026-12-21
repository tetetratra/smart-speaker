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
// 次の会話に持ち越さない記録を除き、原本は一つのファイルに残します。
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
	// 旧版のまま未確定だったツール記録にも、次の会話に向けた既存の印を揃える。
	for i := store.currentStart; i < len(store.records); i++ {
		if store.records[i].Role == types.RoleTool {
			store.records[i].OmitFromPastHistory = true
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

// ConversationSnapshot は過去と今回を同じ読み出し時点から返す。
func (s *Store) ConversationSnapshot() (records []types.ConversationRecord, pastCount int, currentStartID string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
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
	_, _, err := s.AppendToConversation(record)
	return err
}

// AppendToConversation は次の会話が始まったときだけ、前の会話を確定する。
// 後から届く一時的なツール結果は呼び出した会話に属する。記録しなくても、呼び出し元への入力は流す。
func (s *Store) AppendToConversation(record types.ConversationRecord) (visible bool, currentStartID string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.currentStart < len(s.records) {
		current := s.records[s.currentStart]
		currentStartID = current.ID
		// 開始が前の会話だった、遅着の完了通知だけを持ち越さない。
		// 実行記録そのものは、開始時刻と記録順が前後しても残す。
		if record.Role != types.RoleTool && record.OmitFromPastHistory && !record.StartedAt.IsZero() && record.StartedAt.Before(current.CreatedAt) {
			return false, currentStartID, nil
		}
		if startsConversation(record) && record.CreatedAt.Sub(s.lastConversationActivity()) >= ChunkGap {
			kept := pastConversation(s.records[s.currentStart:])
			s.records = append(slices.Clone(s.records[:s.currentStart]), kept...)
			s.currentStart = len(s.records)
			currentStartID = record.ID
		}
	} else {
		currentStartID = record.ID
	}
	s.records = append(s.records, storedRecord{ConversationRecord: cloneRecord(record)})
	return true, currentStartID, s.saveLocked(s.records, s.version)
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
		if record.OmitFromPastHistory && record.Role != types.RoleTool {
			return true
		}
		delivery := spoken[record.ID]
		if record.Role != types.RoleBackground || record.Source != types.BrainSource || record.Recipient != "" || record.Error != "" || delivery == nil {
			return false
		}
		text := normalize(record.Text)
		return text != "" && text == normalize(delivery.String())
	})
	for i := range kept {
		record := &kept[i]
		switch record.Role {
		case types.RoleTool:
			if !record.OmitFromPastHistory {
				continue
			}
			record.Text = record.Source
			record.Reference, record.Arguments, record.Output = "", "", ""
			record.OmitFromPastHistory = false
			if record.Error != "" {
				record.Error = "詳細は省略"
			}
		case types.RoleSystem:
			title := strings.TrimSpace(record.Title)
			if title == "" {
				title, _, _ = strings.Cut(record.Text, "\n")
				title = strings.TrimSpace(title)
			}
			if title != "" {
				record.Text, record.Reference = title, ""
				if record.Error != "" {
					record.Error = "詳細は省略"
				}
			}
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
