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
	for key, value := range map[string]*bool{
		"model_already_knows":  record.ModelAlreadyKnows,
		"model_should_respond": record.ModelShouldRespond,
		"user_already_knows":   record.UserAlreadyKnows,
		"subscribable":         record.Subscribable,
		"realtime_context":     record.RealtimeContext,
	} {
		if value != nil {
			message[key] = *value
		}
	}
	if record.ResponseAuthor != "" {
		message["response_author"] = record.ResponseAuthor
	}
	if record.RetainTitleOnly {
		message["retain_title_only"] = true
	}
	if record.OmitFromPastHistory {
		message["omit_from_past_history"] = true
	}
	if !record.StartedAt.IsZero() {
		message["started_at"] = record.StartedAt
	}
	return message
}
