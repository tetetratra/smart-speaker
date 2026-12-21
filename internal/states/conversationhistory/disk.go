package conversationhistory

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// legacyRecord は v1・v2 の平坦な1行。読み出し時だけ新しい会話入力へ変換する。
type legacyRecord struct {
	types.ConversationRecord
	types.ConversationFlags
	ID, Role, Source, Title string
	CreatedAt               time.Time
	Sender, Recipient       string
	External                bool
	Metadata                map[string]any
	Images                  []struct {
		ID        string `json:"id"`
		MediaType string `json:"media_type"`
		Size      int    `json:"size"`
	}
	Archived bool `json:"archived,omitempty"`
}

func readHistory(raw []byte) (filePayload, error) {
	var header struct {
		Version        int
		SegmentPointer string            `json:"archive"` // 未対応の分割形式を誤って上書きしない。
		Records        []json.RawMessage `json:"records"`
		CurrentStartID string            `json:"current_conversation_start_id"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return filePayload{}, err
	}
	if header.SegmentPointer != "" {
		return filePayload{}, fmt.Errorf("会話履歴の分割保存形式には対応していません")
	}
	result := filePayload{Version: mediaVersion, CurrentStartID: header.CurrentStartID}
	switch header.Version {
	case mediaVersion:
		for _, rawRecord := range header.Records {
			var record storedRecord
			if err := json.Unmarshal(rawRecord, &record); err != nil {
				return filePayload{}, err
			}
			if record.Input.Record == nil {
				return filePayload{}, fmt.Errorf("会話履歴に本文またはメディアがありません")
			}
			result.Records = append(result.Records, record)
		}
	case initialVersion, archivedVersion:
		for _, rawRecord := range header.Records {
			var record legacyRecord
			if err := json.Unmarshal(rawRecord, &record); err != nil {
				return filePayload{}, err
			}
			converted := record.inputs()
			if len(record.Images) > 0 && record.ID == header.CurrentStartID && record.ID != "" {
				result.CurrentStartID = converted[0].Input.ID
			}
			result.Records = append(result.Records, converted...)
		}
	default:
		return filePayload{}, fmt.Errorf("会話履歴の形式に未対応です: version %d", header.Version)
	}
	return result, nil
}

func (record legacyRecord) inputs() []storedRecord {
	input := types.ConversationInput{
		ID: record.ID, Role: record.Role, Source: record.Source, Title: record.Title, CreatedAt: record.CreatedAt,
		Sender: record.Sender, Recipient: record.Recipient, Metadata: record.Metadata, External: record.External,
		ConversationFlags: record.ConversationFlags, Record: record.ConversationRecord,
	}
	// 画像だけの投稿では、旧行のIDを最初の画像の行に残す。
	keepText := len(record.Images) == 0 || record.Role != types.RoleUserPost ||
		record.Text != "" || record.Reference != "" || record.Error != ""
	result := make([]storedRecord, 0, len(record.Images)+1)
	for i, image := range record.Images {
		media := input
		if keepText || i != 0 {
			media.ID = fmt.Sprintf("%s/media/%d", record.ID, i+1)
		}
		media.Title = "画像"
		media.ConversationFlags = types.ConversationFlags{UserAlreadyKnows: true}
		media.Record = types.ConversationMediaRecord{MediaID: image.ID, MediaType: image.MediaType, SizeBytes: image.Size}
		result = append(result, storedRecord{Input: media, Archived: record.Archived})
	}
	if keepText {
		result = append(result, storedRecord{Input: input, Archived: record.Archived})
	}
	return result
}
