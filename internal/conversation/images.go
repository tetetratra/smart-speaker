package conversation

import "github.com/tetetratra/smart-speaker/internal/types"

// ImageContent は文章の履歴の後ろに添える画像。履歴と同じIDを直前に示し、発言との対応を保つ。
func ImageContent(records []types.ConversationInput, urls map[string]string) []any {
	var content []any
	for _, record := range records {
		if media, ok := record.Record.(types.ConversationMediaRecord); ok && urls[media.MediaID] != "" {
			content = append(content,
				map[string]any{"type": "input_text", "text": "添付画像: " + media.MediaID},
				map[string]any{"type": "input_image", "image_url": urls[media.MediaID]},
			)
		}
	}
	return content
}
