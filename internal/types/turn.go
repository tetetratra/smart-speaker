package types

import (
	"context"
	"encoding/json"
)

// 会話の流れ（conversationflow）と、頭脳AI（brain）・読み上げ（realtime-response）のやりとり。

// BrainRequest は頭脳AIへの依頼。依頼の中身は、会話の履歴（共有のストア）から頭脳AIが読み取る。
type BrainRequest struct {
	RequestID string
	// Inputは今回応答する記録。同時に届いた別の記録を対象にしないために渡す。
	Input *ConversationRecord
	// RealtimeHandoff は会話AIから依頼とここまでの応答を引き継いだ場合だけ入る。
	RealtimeHandoff *RealtimeHandoff
	// Silence は再生完了後に返答がなく、続きを考える依頼。新しい入力が来ると Context を取り消す。
	Silence *SilenceFollowup
	// Wake は、この依頼への答えを話すときに半覚醒にすることを表す。
	Wake bool
	// GenerationID は、ユーザーの発話から任せたとき、その発話の世代。後から届いた記録への対応なら0。
	// 0でなければ、世代が進んだ時点で頭脳AIは考えるのをやめる。
	GenerationID GenerationID
}

// ReplyTo は直接の送信者か、後から届く通知に引き継がれた依頼元を返す。
func (req BrainRequest) ReplyTo() string {
	if req.Input == nil {
		return ""
	}
	if req.Input.Sender != "" {
		return req.Input.Sender
	}
	contextText, _ := req.Input.Metadata["context"].(string)
	var context struct {
		ReplyTo string `json:"reply_to"`
	}
	_ = json.Unmarshal([]byte(contextText), &context)
	return context.ReplyTo
}

type SilenceFollowup struct {
	Number  int // 最初の返答を除き、今回が何回目の追い発話か。
	Reply   ConversationRecord
	Context context.Context
}

type RealtimeHandoff struct {
	SpokenReply string
}

// ResponseRequest は、文をRealtimeの会話に足して、そのまま読み上げる依頼。
type ResponseRequest struct {
	ResponseAuthor                          ResponseAuthor
	UsageReplyID, UsageInputID, UsageSource string
	UsageFollowup                           bool
	GenerationID                            GenerationID
	// PlaybackReplyID は、端末の再生完了を待つ頭脳AIの返答のID。
	PlaybackReplyID string
	// Text は、そのまま話させる文章。
	Text string
	// Reference は読み上げず、会話AIへ渡す補足。
	Reference string
	// NewGeneration は、応答の前に新しい世代を始めることを表す。ターンの外で話すとき（後から届いた記録への対応）に使う。
	NewGeneration bool
	// Wake は、待機が終わって話し始めるときに半覚醒にし、会話の時計を進めることを表す。
	Wake bool
}

type EventBrainRequest struct{ BrainRequest }
type EventResponseRequest struct{ ResponseRequest }

// EventVoiceDecision は、会話AIが確定した発話と一次返答・委譲判断を会話の進行係に渡す。
// 次の発話や端末切替で Context が取り消されたら、返答や委譲を行わない。
type EventVoiceDecision struct {
	Record          ConversationRecord
	Reply           string
	DelegateToBrain bool
	Context         context.Context
}

func (EventVoiceDecision) isEvent() {}

// EventVoiceTurnSettled は、その音声に答える依頼を読み上げへ渡し終えたか、無応答で終えたことを知らせる。
type EventVoiceTurnSettled struct{ RecordID string }

func (EventBrainRequest) isEvent()     {}
func (EventResponseRequest) isEvent()  {}
func (EventVoiceTurnSettled) isEvent() {}

// RealtimeSource は、ユーザーの発話・モデルの応答など、Realtime 連携が中身を作った記録の Source。
const RealtimeSource = "realtime"

// SessionStartSource は、Realtime の会話セッションを張ったことを示す目印の記録の Source。
// Realtime はセッションをまたいで会話を覚えていないので、振り分けにはこの目印より後の会話だけを渡す。
const SessionStartSource = "realtime_session"

// BrainSource は、頭脳AIが出した「話す内容」の記録の Source。
const BrainSource = "brain"

// BrainRequestMetadataKey は、頭脳AIの話す内容の記録に、どの依頼への答えかを入れる Metadata のキー。
const BrainRequestMetadataKey = "brain_request"

// BrainNoReplyMetadataKey は、頭脳AIが明示的に無応答を選んだことを示す。
const BrainNoReplyMetadataKey = "brain_no_reply"

// FollowUpOnSilenceKey は頭脳AIが今回の返答について無音の通知を希望したことを示す。
const FollowUpOnSilenceKey = "follow_up_on_silence"

// WakeMetadataKey は、頭脳AIの答えを話すときに半覚醒にすることを伝える Metadata のキー。値は true。
const WakeMetadataKey = "wake"

const UsageOriginMetadataKey = "usage_origin"
const UsageSourceMetadataKey = "usage_source"
