package conversation

import "github.com/tetetratra/smart-speaker/internal/types"

// RecordMessage は、履歴取得と差分配信で共通の画面向けの記録を作る。
func RecordMessage(record types.ConversationRecord, flags *types.ConversationFlags) map[string]any {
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
	if flags != nil {
		message["model_already_knows"] = flags.ModelAlreadyKnows
		message["model_should_respond"] = flags.ModelShouldRespond
		message["user_already_knows"] = flags.UserAlreadyKnows
		message["subscribable"] = flags.Subscribable
		message["realtime_context"] = flags.RealtimeContext
		if flags.RetainTitleOnly {
			message["retain_title_only"] = true
		}
	}
	if record.ResponseAuthor != "" {
		message["response_author"] = record.ResponseAuthor
	}
	if !record.StartedAt.IsZero() {
		message["started_at"] = record.StartedAt
	}
	return message
}
