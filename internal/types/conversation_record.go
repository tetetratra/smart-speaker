package types

import (
	"encoding/json"
	"time"
)

const (
	// TextInputSource は、ユーザーが画面から送った文字入力の Source。
	TextInputSource = "text_input"

	// RoleUser はユーザーの音声発話。
	RoleUser = "user"
	// RoleUserPost はテキスト・画像やHTTP経由で送られた入力。
	RoleUserPost = "user_post"
	// RoleAgent はモデルの発話。
	RoleAgent = "agent"
	// RoleTool は、実行し終えたツール1回分（呼び出しと結果）。
	RoleTool = "tool"
	// RoleBackground は、頼んだ処理（Web 検索、Claude Code など）から、あとで届く結果や知らせ。
	RoleBackground = "background"
	// RoleSystem は、アプリ自身からの知らせ（スケジュールの開始・remind・失敗、発話が遮られた記録、居場所の変化など）。
	RoleSystem = "system"
)

// Role は送り元の種類で決める。スケジュールから呼ばれたか（history_only）では変えない。
// 古い履歴ファイルには tool_call / tool_result の記録が残っているが、変換はしない。

// ResponseAuthor は発話を作ったAI。音声を配信する Source とは別。
type ResponseAuthor string

const (
	ResponseAuthorRealtime ResponseAuthor = "realtime"
	ResponseAuthorBrain    ResponseAuthor = "brain"
)

// BrainReplyIDMetadataKey は発話と重複する元のbrain記録を特定するための内部キー。
const BrainReplyIDMetadataKey = "brain_reply_id"

// ConversationRecord はテキストの記録。共通情報は ConversationInput にある。
type ConversationRecord struct {
	Text string
	// Reference は読み上げず、後の会話の回答に使う補足。
	Reference      string `json:",omitempty"`
	GenerationID   GenerationID
	ResponseAuthor ResponseAuthor `json:"response_author,omitempty"`
	CallID         string         `json:",omitempty"`
	StartedAt      time.Time      `json:",omitzero"`
	Arguments      string         `json:",omitempty"`
	Output         string         `json:",omitempty"`
	Error          string         `json:",omitempty"`
}

// ConversationMediaRecord はメディア1件の参照。画像本体を履歴JSONには含めない。
type ConversationMediaRecord struct {
	MediaID   string `json:"mediaId"`
	MediaType string `json:"mediaType"`
	SizeBytes int    `json:"sizeBytes"`
}

// PreparedConversationImage は入力の検証・前処理を終えた添付画像。MediaType は Data の画像形式。
type PreparedConversationImage struct {
	Data      []byte
	MediaType string
}

// ToolResultRecord は tool 実行結果を履歴へ保存するための payload です。
type ToolResultRecord struct {
	StartedAt    time.Time
	ToolCallID   string
	Name         string
	Output       json.RawMessage
	GenerationID GenerationID
}
