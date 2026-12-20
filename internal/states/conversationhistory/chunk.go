package conversationhistory

import (
	"strings"
	"time"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// startsConversation は、無操作のあとに会話を始め得る入力かどうかを返す。
// センサー、メモリ化の報告、前の依頼の続報は、届いただけでは会話を切り替えない。
func startsConversation(record types.ConversationRecord) bool {
	switch record.Role {
	case types.RoleUser:
		return strings.TrimSpace(record.Text) != ""
	case types.RoleUserPost:
		return true
	case types.RoleSystem:
		return record.ModelShouldRespond != nil && *record.ModelShouldRespond
	}
	return false
}

func advancesConversation(record types.ConversationRecord) bool {
	return startsConversation(record) || record.Role == types.RoleAgent
}

// SplitChunks は保存済みの履歴を会話の塊に分ける。確定と退避は同じ区切りを使う。
func SplitChunks(records []types.ConversationRecord) [][]types.ConversationRecord {
	if len(records) == 0 {
		return nil
	}
	var chunks [][]types.ConversationRecord
	start, lastActive := 0, records[0].CreatedAt
	for i, record := range records[1:] {
		if startsConversation(record) && record.CreatedAt.Sub(lastActive) >= ChunkGap {
			chunks = append(chunks, records[start:i+1])
			start = i + 1
		}
		if advancesConversation(record) && record.CreatedAt.After(lastActive) {
			lastActive = record.CreatedAt
		}
	}
	return append(chunks, records[start:])
}

func (s *Store) lastConversationActivity() time.Time {
	latest := s.records[s.currentStart].CreatedAt
	for i := len(s.records) - 1; i > s.currentStart; i-- {
		if prior := s.records[i]; advancesConversation(prior.ConversationRecord) && prior.CreatedAt.After(latest) {
			latest = prior.CreatedAt
		}
	}
	return latest
}
