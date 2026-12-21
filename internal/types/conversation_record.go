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

// ConversationRecord は LLM に渡す会話履歴の1件です。
type ConversationRecord struct {
	ID   string
	Role string
	Text string
	// Reference は読み上げず、後の会話の回答に使う補足。
	Reference string              `json:",omitempty"`
	Images    []ConversationImage `json:",omitempty"`
	// SenderとRecipientは外部の会話相手の識別名。Recipientが空ならユーザー宛て。
	Sender       string `json:",omitempty"`
	Recipient    string `json:",omitempty"`
	GenerationID GenerationID
	// Source は記録の中身を作った機能。ツールの記録ならツール名、それ以外は schedule・claude_code・realtime など。
	// ツール名に合わせて、スネークケースの1語にする。
	Source         string
	ResponseAuthor ResponseAuthor `json:"response_author,omitempty"`
	Metadata       map[string]any
	CreatedAt      time.Time
	// 記録時の ConversationInput のフラグ。nil は古い記録に項目がなく、値が分からないことを表す。
	ModelAlreadyKnows  *bool `json:"model_already_knows,omitempty"`
	ModelShouldRespond *bool `json:"model_should_respond,omitempty"`
	UserAlreadyKnows   *bool `json:"user_already_knows,omitempty"`
	Subscribable       *bool `json:"subscribable,omitempty"`
	RealtimeContext    *bool `json:"realtime_context,omitempty"`
	// OmitFromPastHistory は発行元が付ける「現在の会話だけ」の印。
	// RetainTitleOnly も付いていれば、行は捨てず、詳細を見出しだけに置き換える。
	OmitFromPastHistory bool `json:"omit_from_past_history,omitempty"`
	// RetainTitleOnly は過去への移動時に発行元の Title だけを本文として残す指定。
	// どちらの指定もない通常の発話は全文を保持する。
	RetainTitleOnly bool `json:"retain_title_only,omitempty"`
	// 以下は画面の表示用。Text はモデル向けに今の形のまま残し、同じ内容を重ねて持つ。
	// 古い履歴ファイルには無い項目なので、空なら保存しない。
	// Title は発行元が完成させた履歴の見出し。表示時や過去への移動時に Source や本文から組み立て直さない。
	Title    string `json:",omitempty"`
	External bool   `json:",omitempty"`
	CallID   string `json:",omitempty"`
	// StartedAt は画面で呼び出し順に並べるための実行開始時刻。CreatedAtは結果を受け取った時刻のままにする。
	StartedAt time.Time `json:",omitzero"`
	Arguments string    `json:",omitempty"`
	Output    string    `json:",omitempty"`
	// Error は失敗の内容。空でなければ、Role によらず失敗として画面に出す。
	Error string `json:",omitempty"`
}

// ConversationImage は会話に添付した画像の参照。画像本体は履歴JSONとは別のファイルに保存する。
type ConversationImage struct {
	ID        string `json:"id"`
	MediaType string `json:"media_type"`
	Size      int    `json:"size"`
}

// PreparedConversationImage は入力の検証・前処理を終えた添付画像。MediaType は Data の画像形式。
type PreparedConversationImage struct {
	Data      []byte
	MediaType string
}

// ToolResultRecord は tool 実行結果を履歴へ保存するための payload です。
type ToolResultRecord struct {
	OmitFromPastHistory bool
	StartedAt           time.Time
	ToolCallID          string
	Name                string
	Output              json.RawMessage
	GenerationID        GenerationID
}
