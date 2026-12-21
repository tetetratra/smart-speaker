package conversation

import "github.com/tetetratra/smart-speaker/internal/types"

// RecordMessage は、履歴取得と差分配信で共通の画面向けの記録を作る。
func RecordMessage(input types.ConversationInput) map[string]any {
	f := input.ConversationFlags
	message := map[string]any{
		"id":                   input.ID,
		"role":                 input.Role,
		"source":               input.Source,
		"sender":               input.Sender,
		"recipient":            input.Recipient,
		"title":                input.Title,
		"created_at":           input.CreatedAt,
		"model_already_knows":  f.ModelAlreadyKnows,
		"model_should_respond": f.ModelShouldRespond,
		"user_already_knows":   f.UserAlreadyKnows,
		"subscribable":         f.Subscribable,
		"realtime_context":     f.RealtimeContext,
	}
	if f.RetainTitleOnly {
		message["retain_title_only"] = true
	}
	if record, ok := input.Record.(types.ConversationRecord); ok {
		// 既存のHTTP利用者とWeb画面は本文の項目を行の直下から読む。
		message["record"] = map[string]string{"kind": "text"}
		message["generation_id"] = uint64(record.GenerationID)
		message["text"] = record.Text
		message["call_id"] = record.CallID
		message["arguments"] = record.Arguments
		message["output"] = record.Output
		message["error"] = record.Error
		if record.ResponseAuthor != "" {
			message["response_author"] = record.ResponseAuthor
		}
		if !record.StartedAt.IsZero() {
			message["started_at"] = record.StartedAt
		}
	} else if record, err := input.ConversationRecordJSON(); err == nil {
		message["record"] = record
	}
	return message
}
