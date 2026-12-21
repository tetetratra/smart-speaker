package types

import (
	"encoding/json"
	"fmt"
)

// ConversationRecordJSON は保存と履歴APIで共有するタグ付きレコード。
func (input ConversationInput) ConversationRecordJSON() (any, error) {
	switch record := input.Record.(type) {
	case nil:
		return nil, fmt.Errorf("会話レコードがありません")
	case ConversationRecord:
		return struct {
			Kind string `json:"kind"`
			ConversationRecord
		}{"text", record}, nil
	case ConversationMediaRecord:
		return struct {
			Kind string `json:"kind"`
			ConversationMediaRecord
		}{"media", record}, nil
	default:
		return nil, fmt.Errorf("未対応の会話レコード: %T", record)
	}
}

type conversationInputJSON ConversationInput

func (input ConversationInput) MarshalJSON() ([]byte, error) {
	record, err := input.ConversationRecordJSON()
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		conversationInputJSON
		Record any `json:"record"`
	}{conversationInputJSON(input), record})
}

func (input *ConversationInput) UnmarshalJSON(data []byte) error {
	var wire struct {
		conversationInputJSON
		Record json.RawMessage `json:"record"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	var tag struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(wire.Record, &tag); err != nil {
		return err
	}
	sm := ConversationInput(wire.conversationInputJSON)
	switch tag.Kind {
	case "text":
		var record struct {
			ConversationRecord
			Error string
		}
		if err := json.Unmarshal(wire.Record, &record); err != nil {
			return err
		}
		sm.Record = record.ConversationRecord
		if sm.Error == "" {
			sm.Error = record.Error
		}
	case "media":
		var record ConversationMediaRecord
		if err := json.Unmarshal(wire.Record, &record); err != nil {
			return err
		}
		sm.Record = record
	default:
		return fmt.Errorf("未対応の会話レコードの種類: %q", tag.Kind)
	}
	*input = sm
	return nil
}
