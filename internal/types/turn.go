package types

import (
	"context"
	"encoding/json"
)

// 会話の流れ（conversationflow）と、振り分け（decision）・頭脳AI（brain）・応答生成（realtime-response）のやりとり。

// DecisionChoice は、ユーザーの発話1回をどう扱うかの判定結果。
type DecisionChoice string

const (
	// DecisionRespond は、Realtime がそのまま返す。
	DecisionRespond DecisionChoice = "respond"
	// DecisionDelegate は、頭脳AIに任せる。
	DecisionDelegate DecisionChoice = "delegate"
	// DecisionWait は、発言の続きを待つ（何もしない）。
	DecisionWait DecisionChoice = "wait"
	// DecisionIgnore は、自分宛てではないので応答しない（何もしない）。
	DecisionIgnore DecisionChoice = "ignore"
)

// DecisionRequest は、ユーザーの発話1回の判定依頼。今回の発話を含む会話の履歴は、decision が共有のストアから読む。
type DecisionRequest struct {
	TurnID       string
	GenerationID GenerationID
	// SpeechPaused は、この発話の話し始めで、アシスタントの発話を途中で一時停止したか。
	SpeechPaused bool
}

// Decision は判定結果。
type Decision struct {
	TurnID       string
	GenerationID GenerationID
	Choice       DecisionChoice
}

// BrainRequest は頭脳AIへの依頼。依頼の中身は、会話の履歴（共有のストア）から頭脳AIが読み取る。
type BrainRequest struct {
	RequestID string
	// Inputは今回応答する記録。同時に届いた別の記録を対象にしないために渡す。
	Input *ConversationRecord
	// RealtimeHandoff は会話AIが実行できず、ここまでの応答を引き継いだ場合だけ入る。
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

// ResponseRequest は、realtime-response への応答依頼。system の item に Notice を足してから応答を作らせる。
// Text があれば応答は作らせず、その文章を Realtime の会話に足して、そのまま話させる。
type ResponseRequest struct {
	GenerationID GenerationID
	// PlaybackReplyID は、端末の再生完了を待つ頭脳AIの返答のID。
	PlaybackReplyID string
	// Notice は、system の item に時刻と一緒に入れる、この応答だけへの指示。
	Notice string
	// Text は、そのまま話させる文章。
	Text string
	// Reference は読み上げず、会話AIへ渡す補足。
	Reference string
	// NewGeneration は、応答の前に新しい世代を始めることを表す。ターンの外で話すとき（後から届いた記録への対応）に使う。
	NewGeneration bool
	// Wake は、待機が終わって話し始めるときに半覚醒にし、会話の時計を進めることを表す。
	Wake bool
}

// CandidateKind は、判定の前に先に作っておく応答の候補の種類。
type CandidateKind string

const (
	// CandidateRespond は、Realtime がそのまま返す場合の応答。
	CandidateRespond CandidateKind = "respond"
	// CandidateFirst は、頭脳AIに任せる場合の一次応答（考えている間の前置き）。
	CandidateFirst CandidateKind = "first"
)

// UtteranceCommitted は、ユーザーの発話が確定した（書き起こしはまだ）ことの知らせ。
// UtteranceID は、あとで届くこの発話の記録の ID と同じ。
type UtteranceCommitted struct {
	UtteranceID  string
	GenerationID GenerationID
}

// ResponseCandidate は、作らせる候補1つ。Notice は、この候補だけへの指示（一次応答なら「答えを用意中。」で始まる指示）。
type ResponseCandidate struct {
	Kind   CandidateKind
	Notice string
}

// ResponseCandidatesRequest は、発話1回に対して、判定の前に応答の候補を作らせる依頼。
type ResponseCandidatesRequest struct {
	UtteranceID  string
	GenerationID GenerationID
	Candidates   []ResponseCandidate
}

// ResponseCandidateResult は、できあがった候補の文章。作れなかったときは OK が false。
type ResponseCandidateResult struct {
	UtteranceID string
	Kind        CandidateKind
	Text        string
	OK          bool
	Handoff     bool
}

type EventDecisionRequest struct{ DecisionRequest }
type EventDecision struct{ Decision }
type EventBrainRequest struct{ BrainRequest }
type EventResponseRequest struct{ ResponseRequest }
type EventUtteranceCommitted struct{ UtteranceCommitted }
type EventResponseCandidates struct{ ResponseCandidatesRequest }
type EventResponseCandidate struct{ ResponseCandidateResult }

func (EventDecisionRequest) isEvent()    {}
func (EventDecision) isEvent()           {}
func (EventBrainRequest) isEvent()       {}
func (EventResponseRequest) isEvent()    {}
func (EventUtteranceCommitted) isEvent() {}
func (EventResponseCandidates) isEvent() {}
func (EventResponseCandidate) isEvent()  {}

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

// SpeechPausedMetadataKey は、ユーザーの発話の記録に、話し始めでアシスタントの発話を途中で一時停止したことを入れる Metadata のキー。値は true。
// 振り分けが、相槌で止めていた続きを捨てないようにするのに使う。
const SpeechPausedMetadataKey = "speech_paused"
