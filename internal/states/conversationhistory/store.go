package conversationhistory

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
	mediaVersion    = 3
	// ChunkGap は新しい会話と、メモリ化する会話の塊を分ける同じ境目。
	ChunkGap = 30 * time.Minute
)

// Store は会話履歴の正本です。記録係（conversationrecorder）が記録し、再接続時の文脈の復元と古い履歴のメモリ化に使います。
// 履歴は一つのファイルに保存します。
// 通常の応答・画面・メモリ化には未アーカイブの記録だけを渡します。
type Store struct {
	mu           sync.RWMutex
	path         string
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
			out = append(out, cloneInput(rec.Input))
		}
	}
	return out
}

func cloneInput(input types.ConversationInput) types.ConversationInput {
	input.Metadata = maps.Clone(input.Metadata)
	return input
}

// ConversationSnapshot は過去と今回を同じ読み出し時点から返す。
func (s *Store) ConversationSnapshot() (records []types.ConversationInput, pastCount int, currentStartID string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.conversationSnapshotLocked()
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
		if startsConversation(input) && input.CreatedAt.Sub(s.lastConversationActivity()) >= ChunkGap {
			kept := pastConversation(s.records[s.currentStart:])
			s.records = append(slices.Clone(s.records[:s.currentStart]), kept...)
			s.currentStart = len(s.records)
			currentStartID = input.ID
		}
	} else {
		currentStartID = input.ID
	}
	s.records = append(s.records, storedRecord{Input: cloneInput(input)})
	return currentStartID, s.saveLocked(s.records)
}

// pastConversation は、通知とツールの詳細を省き、読み上げ済みの発話と重複するbrain記録を落とす。
// 再生できなかった回答・外部宛て・過去の出どころ不明の発話は別の記録で代用しない。
func pastConversation(records []storedRecord) []storedRecord {
	spoken := map[string]*strings.Builder{}
	for _, saved := range records {
		input := saved.Input
		record := input.TextRecord()
		if input.Role != types.RoleAgent || record.ResponseAuthor != types.ResponseAuthorBrain {
			continue
		}
		replyID, _ := input.Metadata[types.BrainReplyIDMetadataKey].(string)
		if replyID == "" {
			continue
		}
		if spoken[replyID] == nil {
			spoken[replyID] = new(strings.Builder)
		}
		spoken[replyID].WriteString(record.Text)
	}
	normalize := func(text string) string { return strings.Join(strings.Fields(text), "") }
	kept := slices.DeleteFunc(slices.Clone(records), func(saved storedRecord) bool {
		input := saved.Input
		record := input.TextRecord()
		delivery := spoken[input.ID]
		if input.Role != types.RoleBackground || input.Source != types.BrainSource || input.Recipient != "" || record.Error != "" || delivery == nil {
			return false
		}
		text := normalize(record.Text)
		return text != "" && text == normalize(delivery.String())
	})
	for i := range kept {
		input := &kept[i].Input
		// 本文を残す発言などは変更しない。詳細を落とす記録には、発行元が作った見出しだけを残す。
		record, ok := input.Record.(types.ConversationRecord)
		if !ok || !input.RetainTitleOnly {
			continue
		}
		record.Text = ""
		record.Reference, record.Arguments, record.Output = "", "", ""
		input.RetainTitleOnly = false
		if record.Error != "" {
			record.Error = "詳細は省略"
		}
		input.Record = record
	}
	return kept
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
