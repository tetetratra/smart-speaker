package realtime

import (
	"time"

	"github.com/tetetratra/smart-speaker/internal/conversation"
)

// sendNotice は、応答の前に日時の知らせと、この応答だけへの指示を system のメッセージで会話の末尾に足す。
// 指示（instructions）を応答ごとに変えると入力の先頭が変わり、会話全体でキャッシュが効かなくなるため、会話の末尾に足す。
// 古い知らせは消さずに残す。途中の項目を消すと、そこから後ろのキャッシュが効かなくなるため。
func (s *stage) sendNotice(now time.Time, oneOff string) {
	text := conversation.TimeNotice(now)
	if oneOff != "" {
		text += "\n## この応答だけへの指示\n" + oneOff
	}
	s.transport.send(map[string]any{"type": "conversation.item.create", "item": map[string]any{"type": "message", "role": "system", "content": []any{map[string]any{"type": "input_text", "text": text}}}})
}
