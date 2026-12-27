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
	// RoleAgentReply は頭脳AIが用意した返答。読み上げた発話とは別の記録。
	RoleAgentReply = "agent_reply"
	// RoleAgent はモデルが実際に読み上げた発話。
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

// ConversationRecord はテキストの記録。共通情報は ConversationInput にある。
type ConversationRecord struct {
	Text string
}

// ConversationMediaRecord はメディア1件の参照。画像本体を履歴JSONには含めない。
type ConversationMediaRecord struct {
	MediaID   string `json:"mediaId"`
	MediaType string `json:"mediaType"`
	SizeBytes int    `json:"sizeBytes"`
}

// ConversationImagePathPrefix は既存の保存済み画像取得APIのパスです。
const ConversationImagePathPrefix = "/api/conversation/images/"

// ImagePath はブラウザが画像を表示するための、同一サーバー上の相対URLです。
func (r ConversationMediaRecord) ImagePath() string { return ConversationImagePathPrefix + r.MediaID }

// ReferenceText は画像本体をモデルへ送らないときにも、必要に応じて再取得できるよう残す参照。
func (r ConversationMediaRecord) ReferenceText() string {
	return "[添付画像: " + r.MediaID + "]"
}

// PreparedConversationImage は入力の検証・前処理を終えた添付画像。MediaType は Data の画像形式。
type PreparedConversationImage struct {
	Data      []byte
	MediaType string
}

// ToolResultRecord は tool 実行結果を履歴へ保存するための payload です。
type ToolResultRecord struct {
	// ImageURLsは文章の結果から分離して運ぶ。頭脳AIが添付画像の実体を保存し、次のAPI入力へ渡す。
	ImageURLs    []string `json:"-"`
	StartedAt    time.Time
	ToolCallID   string
	Name         string
	Output       json.RawMessage
	GenerationID GenerationID
}
