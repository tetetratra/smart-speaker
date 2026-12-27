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
	Reference, Error        string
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
			var wire struct {
				Input    json.RawMessage `json:"input"`
				Archived bool            `json:"archived,omitempty"`
			}
			if err := json.Unmarshal(rawRecord, &wire); err != nil {
				return filePayload{}, err
			}
			record := storedRecord{Archived: wire.Archived}
			if len(wire.Input) == 0 {
				return filePayload{}, fmt.Errorf("会話履歴に本文またはメディアがありません")
			}
			if err := json.Unmarshal(wire.Input, &record.Input); err != nil {
				return filePayload{}, err
			}
			var old struct {
				Record          struct{ Reference string } `json:"record"`
				RetainTitleOnly *bool                      `json:"retain_title_only"`
			}
			if err := json.Unmarshal(wire.Input, &old); err != nil {
				return filePayload{}, err
			}
			// 旧版では画像を常に過去の詳細省略対象にしていた。指定を保存していない画像だけ、その意図を引き継ぐ。
			if _, ok := record.Input.Record.(types.ConversationMediaRecord); ok && old.RetainTitleOnly == nil {
				record.Input.RetainTitleOnly = true
			}
			result.Records = appendWithReference(result.Records, record, old.Record.Reference)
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
		Sender: record.Sender, Recipient: record.Recipient, Error: record.Error, External: record.External,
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
		media.ConversationFlags = types.ConversationFlags{UserAlreadyKnows: true, RetainTitleOnly: true}
		media.Record = types.ConversationMediaRecord{MediaID: image.ID, MediaType: image.MediaType, SizeBytes: image.Size}
		result = append(result, storedRecord{Input: media, Archived: record.Archived})
	}
	if keepText {
		result = appendWithReference(result, storedRecord{Input: input, Archived: record.Archived}, record.Reference)
	}
	return result
}

// appendWithReference は旧ファイルの補足欄を別の行として読み込む。
// 元の行のIDと退避状態は変えない。次回の保存では補足も通常の行になる。
func appendWithReference(records []storedRecord, row storedRecord, reference string) []storedRecord {
	records = append(records, row)
	if reference == "" {
		return records
	}
	input := row.Input
	return append(records, storedRecord{Archived: row.Archived, Input: types.ConversationInput{
		ID: input.ID + "/reference", Role: types.RoleBackground, Source: input.Source,
		Title: "補足（読み上げない）", CreatedAt: input.CreatedAt, Sender: input.Sender, Recipient: input.Recipient, External: input.External,
		Record:            types.ConversationRecord{Text: reference},
		ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: input.ModelAlreadyKnows, UserAlreadyKnows: input.UserAlreadyKnows, RetainTitleOnly: input.RetainTitleOnly},
	}})
}
