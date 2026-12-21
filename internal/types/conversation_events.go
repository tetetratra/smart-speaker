package types

// 記録係（conversationrecorder）とやりとりするイベント。会話の中身は EventConversationInput で運び、
// 会話の時計を進める合図は、別のイベントで運ぶ。

// ConversationInput は保存する記録と、モデルとユーザーがその記録をもう知っているかを持つ。
// 記録係はフラグを本文とは分けてそのまま履歴に保存する。
type ConversationInput struct {
	Record ConversationRecord
	ConversationFlags
}

// ConversationFlags は入力と保存済み履歴で共有する処理・表示の指定。
type ConversationFlags struct {
	// ModelAlreadyKnows は、モデルがもう知っている（文脈に足さず、記録だけする）ことを表す。
	ModelAlreadyKnows bool `json:"model_already_knows"`
	// ModelShouldRespond は、モデルに文脈へ足したうえで応答も依頼することを表す。
	// ModelAlreadyKnows が true のときは使わない。
	ModelShouldRespond bool `json:"model_should_respond"`
	// UserAlreadyKnows は、ユーザーがもう知っている（ホワイトボードには出さない）ことを表す。
	UserAlreadyKnows bool `json:"user_already_knows"`
	// Subscribable は、スケジュールが購読できる記録であることを表す。記録係（conversationrecorder）が記録したあと、スケジュールへも流す。
	// 立てるのは記録を作って送る側だけ。スケジュールの実行結果には立てない（自分の結果で発火し続けないように）。
	Subscribable bool `json:"subscribable"`
	// RealtimeContext は、会話AIにこの記録を参考情報として追加することを表す。
	// すでに送った音声の書き起こしや、別経路で読み上げる返答は含めない。
	RealtimeContext bool `json:"realtime_context"`
	// RetainTitleOnly は過去の履歴に移るとき見出しだけを残す指定。
	RetainTitleOnly bool `json:"retain_title_only,omitempty"`
}

// EventConversationInput は会話の中身を運ぶ。
type EventConversationInput struct{ ConversationInput }

// EventConversationActive は、相手に向けた合図があったことを会話の時計（conversationclock）へ知らせる。
// 会話AIが応答するか頭脳AIに任せた発話と、タップなどで半覚醒になったときに流す。
type EventConversationActive struct {
	// 計測上の由来。会話の時計を進める条件は変えない。
	Source, RecordID string
}

// EventConversationRecordAdded は、記録係（conversationrecorder）が保存した記録を画面へ知らせる。
// 世代を持たないので、世代フィルタに捨てられない（世代判定の破棄対象に加えないこと）。
type EventConversationRecordAdded struct {
	ConversationRecord
	*ConversationFlags
	CurrentConversationStartID string
}

func (EventConversationInput) isEvent()       {}
func (EventConversationActive) isEvent()      {}
func (EventConversationRecordAdded) isEvent() {}
