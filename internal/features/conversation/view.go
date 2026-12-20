package conversation

import "github.com/tetetratra/smart-speaker/internal/types"

// RecordMessage は、履歴取得と差分配信で共通の画面向けの記録を作る。
func RecordMessage(record types.ConversationRecord) map[string]any {
	message := map[string]any{
		"id":            record.ID,
		"role":          record.Role,
		"generation_id": uint64(record.GenerationID),
		"text":          record.Text,
		"images":        record.Images,
		"source":        record.Source,
		"sender":        record.Sender,
		"recipient":     record.Recipient,
		"title":         record.Title,
		"call_id":       record.CallID,
		"arguments":     record.Arguments,
		"output":        record.Output,
		"error":         record.Error,
		"created_at":    record.CreatedAt,
	}
	if record.Routing != nil {
		message["routing"] = record.Routing
	}
	if !record.StartedAt.IsZero() {
		message["started_at"] = record.StartedAt
	}
	return message
}
