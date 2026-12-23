package types

import "time"

// 記録係（conversationrecorder）とやりとりするイベント。会話の中身は EventConversationInput で運び、
// 会話の時計を進める合図は、別のイベントで運ぶ。

// ConversationInput は保存する記録と、モデルとユーザーがその記録をもう知っているかを持つ。
// 記録係はフラグを本文とは分けてそのまま履歴に保存する。
type ConversationInput struct {
	ID        string
	Role      string
	Source    string
	CreatedAt time.Time
	Title     string              `json:",omitempty"`
	Sender    string              `json:",omitempty"`
	Recipient string              `json:",omitempty"`
	External  bool                `json:",omitempty"`
	Error     string              `json:",omitempty"`
	Record    ConversationPayload `json:"-"`
	ConversationFlags
}

// ConversationPayload は1件の入力に入る本文かメディア。実体の型はこのパッケージで定義する。
type ConversationPayload interface{ conversationPayload() }

func (ConversationRecord) conversationPayload()      {}
func (ConversationMediaRecord) conversationPayload() {}

// TextRecord は本文の項目を読む。メディアに本文はない。
func (input ConversationInput) TextRecord() ConversationRecord {
	record, _ := input.Record.(ConversationRecord)
	return record
}

func (input ConversationInput) WithFlags(flags ConversationFlags) ConversationInput {
	input.ConversationFlags = flags
	return input
}

// ConversationFlags は入力と保存済み履歴で共有する処理・表示の指定。
type ConversationFlags struct {
	// ModelAlreadyKnows は、モデルがもう知っている（文脈に足さず、記録だけする）ことを表す。
	ModelAlreadyKnows bool `json:"model_already_knows"`
	// ModelShouldRespond は、モデルに文脈へ足したうえで応答も依頼することを表す。
	// ModelAlreadyKnows が true のときは使わない。
	ModelShouldRespond bool `json:"model_should_respond"`
	// UserAlreadyKnows は、ユーザー向けのイベント履歴・トーストに見せる必要がないことを表す。記録とAIへの入力は変更しない。
	UserAlreadyKnows bool `json:"user_already_knows"`
	// Subscribable は、スケジュールが購読できる記録であることを表す。記録係（conversationrecorder）が記録したあと、スケジュールへも流す。
	// 立てるのは記録を作って送る側だけ。スケジュールの実行結果には立てない（自分の結果で発火し続けないように）。
	Subscribable bool `json:"subscribable"`
	// RealtimeContext は、会話AIにこの記録を参考情報として追加することを表す。
	// すでに送った音声の書き起こしや、別経路で読み上げる返答は含めない。
	RealtimeContext bool `json:"realtime_context"`
	// RetainTitleOnly は過去の会話をモデルへ渡すときに見出しだけにする指定。保存済みの本文は保持する。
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
	ConversationInput
	CurrentConversationStartID string
}

func (EventConversationInput) isEvent()       {}
func (EventConversationActive) isEvent()      {}
func (EventConversationRecordAdded) isEvent() {}

// EventConversationDelivery は外から届いた入力と、保存しない返答先を会話の進行係へ渡す。
type EventConversationDelivery struct {
	ConversationInput
	ReplyTo          string
	ScheduleMetadata map[string]any
}

// EventScheduleTrigger は購読スクリプトに渡す。その実行に必要なデータは履歴を経由しない。
type EventScheduleTrigger struct {
	Source, Title, Text string
	CreatedAt           time.Time
	Metadata            map[string]any
}

func (EventConversationDelivery) isEvent() {}
func (EventScheduleTrigger) isEvent()      {}

// EventScreenNavigation は接続中のブラウザに画面切替を依頼する。履歴から再生しない。
type EventScreenNavigation struct{ Screen string }

func (EventScreenNavigation) isEvent() {}
