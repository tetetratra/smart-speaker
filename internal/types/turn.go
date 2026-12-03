package types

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
	// GenerationID は、ユーザーの発話から任せたとき、その発話の世代。後から届いた記録への対応なら0。
	// 0でなければ、世代が進んだ時点で頭脳AIは考えるのをやめる。
	GenerationID GenerationID
	// Chat は、チャット画面から直接頼まれた依頼か。返答は Realtime を通さず、画面にそのまま出す本文として返す。
	Chat bool
}

// ResponseRequest は、realtime-response への応答依頼。system の item に Notice を足してから応答を作らせる。
// Text があれば応答は作らせず、その文章を Realtime の会話に足して、そのまま話させる（先に作っておいた候補を使うとき）。
type ResponseRequest struct {
	GenerationID GenerationID
	// Notice は、system の item に時刻と一緒に入れる文（頭脳AIの話す内容、この応答だけへの指示）。
	Notice string
	// Text は、そのまま話させる文章。
	Text string
	// NewGeneration は、応答の前に新しい世代を始めることを表す。ターンの外で話すとき（後から届いた記録への対応）に使う。
	NewGeneration bool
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
}

type EventDecisionRequest struct{ DecisionRequest }
type EventDecision struct{ Decision }
type EventBrainRequest struct{ BrainRequest }
type EventResponseRequest struct{ ResponseRequest }
type EventUtteranceCommitted struct{ UtteranceCommitted }
type EventResponseCandidates struct{ ResponseCandidatesRequest }
type EventResponseCandidate struct{ ResponseCandidateResult }

// EventBrainCancel は、チャット画面から頼んで頭脳AIが考えている依頼を、すべて打ち切らせる。
type EventBrainCancel struct{}

func (EventDecisionRequest) isEvent()    {}
func (EventDecision) isEvent()           {}
func (EventBrainRequest) isEvent()       {}
func (EventResponseRequest) isEvent()    {}
func (EventUtteranceCommitted) isEvent() {}
func (EventResponseCandidates) isEvent() {}
func (EventResponseCandidate) isEvent()  {}
func (EventBrainCancel) isEvent()        {}

// RealtimeSource は、ユーザーの発話・モデルの応答など、Realtime 連携が中身を作った記録の Source。
const RealtimeSource = "realtime"

// SessionStartSource は、Realtime の会話セッションを張ったことを示す目印の記録の Source。
// Realtime はセッションをまたいで会話を覚えていないので、振り分けにはこの目印より後の会話だけを渡す。
const SessionStartSource = "realtime_session"

// BrainSource は、頭脳AIが出した「話す内容」の記録の Source。
const BrainSource = "brain"

// ChatSource は、チャット画面での入力と、それへの頭脳AIの返答の記録の Source。
// 入力は user、返答は agent の記録にする。
const ChatSource = "chat"

// BrainRequestMetadataKey は、頭脳AIの話す内容の記録に、どの依頼への答えかを入れる Metadata のキー。
const BrainRequestMetadataKey = "brain_request"

// SpeechPausedMetadataKey は、ユーザーの発話の記録に、話し始めでアシスタントの発話を途中で一時停止したことを入れる Metadata のキー。値は true。
// 振り分けが、相槌で止めていた続きを捨てないようにするのに使う。
const SpeechPausedMetadataKey = "speech_paused"
