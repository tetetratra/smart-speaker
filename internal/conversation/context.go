package conversation

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// HistoryReferenceBytes は、頭脳AIに画像の参照だけを渡す、確定済みの履歴のUTF-8バイト数を返す。
func HistoryReferenceBytes(records []types.ConversationInput) int {
	total := 0
	for _, record := range records {
		total += len(ContextRecord(record)) + 1
	}
	return total
}

// HistoryBytes は、記録の文章のUTF-8バイト数と添付画像の保存サイズの合計を返す。
// 画像を展開する場合の大きさを測る。
func HistoryBytes(records []types.ConversationInput) int {
	total := HistoryReferenceBytes(records)
	for _, record := range records {
		if media, ok := record.Record.(types.ConversationMediaRecord); ok {
			total += media.SizeBytes
		}
	}
	return total
}

// historyLegend は、過去の会話の各行の読み方。ロールの意味はモデルに伝えないと区別しにくい。
const historyLegend = `各行は「[日時] ロール(出どころ) 見出し="…": 本文」の形です。見出しや本文が空の場合は省略します。日時は日本時間です。
- user: ユーザーの音声発話
- user_post: テキスト・画像やHTTP経由で送られた入力（senderがあればその相手からの入力）
- agent: あなた自身の発話
- tool: あなたが実行したツール1回分（ツール名: 引数 → 結果）
- background: 頼んだ処理（Claude Code など）から、あとで届いた結果や知らせ
- system: アプリからの知らせ（スケジュール、発話が遮られた記録、居場所の変化など）
`

// ContextHistoryHeading は、画面に出る会話記録の役割をモデルに伝える見出し。
const ContextHistoryHeading = "## 過去の会話\n" + historyLegend + "\n"

// RestoreContext は接続時に渡す文脈を作る。履歴はメモリ化で一定の大きさに保つので、ここでは切り詰めない。
// 変わりにくい長期メモリを先に、末尾に増えていく会話を後に置き、接続をまたいでも先頭がそろうようにする。
func RestoreContext(records []types.ConversationInput, memories []string) string {
	var text strings.Builder
	if len(memories) > 0 {
		text.WriteString("## 長期メモリ\n")
		for _, memory := range memories {
			text.WriteString("- " + memory + "\n")
		}
	}
	if len(records) > 0 {
		if text.Len() > 0 {
			text.WriteByte('\n')
		}
		text.WriteString(ContextHistoryHeading)
		for _, record := range records {
			text.WriteString(ContextRecord(record))
			text.WriteByte('\n')
		}
	}
	return text.String()
}

// ContextRecord は記録を1行にする。ID や世代などの内部の項目と、音声の未送信部分などのメタデータは渡さない。
// 本文の改行はそのまま残す。日時で始まる行が記録の区切りになる。
func ContextRecord(record types.ConversationInput) string {
	label := record.Role
	// ツールの本文はツール名で始まるので、出どころを重ねない。
	if record.Source != "" && record.Source != "realtime" && record.Role != types.RoleTool {
		label += "(" + record.Source + ")"
	}
	if record.Sender != "" || record.Recipient != "" {
		parties, _ := json.Marshal(map[string]string{"sender": record.Sender, "recipient": record.Recipient})
		label += " " + string(parties)
	}
	if record.Title != "" {
		label += " 見出し=" + strconv.Quote(record.Title)
	}
	line := "[" + record.CreatedAt.In(japanLocation).Format("01/02 15:04") + "] " + label
	switch body := record.Record.(type) {
	case types.ConversationRecord:
		if body.Text != "" {
			line += ": " + body.Text
		}
		if body.Reference != "" {
			line += "\n補足（読み上げない）: " + body.Reference
		}
	case types.ConversationMediaRecord:
		line += fmt.Sprintf("\n[添付画像: %s]", body.MediaID)
	}
	return line
}
