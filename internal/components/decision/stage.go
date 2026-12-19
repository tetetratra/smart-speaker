// Package decision は、ユーザーの発話1回をどう扱うかを Decisions API で判定する。
// 判定の依頼（EventDecisionRequest）を受け、会話の履歴を共有のストアから読んで判定し、結果（EventDecision）を返す。
// 判定結果をどう使うかは会話の流れ（conversationflow）が決める。
package decision

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/conversation"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/openaiapi"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type Config struct {
	APIKey string
	// Model は Decisions API のモデル。今使えるのは gpt-6-luna だけ。
	Model    string
	Endpoint string
	History  *conversationhistory.Store
	// QuietAfter は、前に相手にした発話からこれだけ空いたら、時間が空いたとみなす長さ。0以下なら既定の5分。
	QuietAfter time.Duration
	// WakeMode は、半覚醒（タップで呼ばれた）かを見るのに使う。nil ならまどろみモードは使わない。
	WakeMode *wakemode.Store
	// Client はテストで差し替える。nil なら http.DefaultClient に時間切れを付けたものを使う。
	Client *http.Client
}

// defaultQuietAfter は、時間が空いたとみなす既定の長さ。
const defaultQuietAfter = 5 * time.Minute

type stage struct {
	node  *graph.Stage
	cfg   Config
	tasks sync.WaitGroup
	// previous は前回の判定に渡した会話。キャッシュの境目を置く位置を決めるのに使う。判定は並行して動くので mu で守る。
	mu       sync.Mutex
	previous string
	// lastActive は、最後に相手にすると判定した（EventConversationActive を出した）時刻。時間が空いたかの判定に使う。
	// 会話の時計（conversationclock）も同じイベントで進むので、ここで覚えておけば時計から読まなくてよい。
	lastActive time.Time
}

func NewStage(cfg Config) (*graph.Stage, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("decision: API key is required")
	}
	if cfg.History == nil {
		return nil, fmt.Errorf("decision: 履歴のStoreが必要")
	}
	if cfg.Model == "" {
		cfg.Model = "gpt-6-luna"
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://api.openai.com/v1/decisions"
	}
	if cfg.QuietAfter <= 0 {
		cfg.QuietAfter = defaultQuietAfter
	}
	if cfg.Client == nil {
		// 判定が返らないとユーザーは無言で待つことになるので、長く待たずに頭脳AIへ回す。
		cfg.Client = &http.Client{Timeout: 10 * time.Second}
	}
	s := &stage{cfg: cfg}
	s.node = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), Run: s.run, CloseFn: func() error { return nil }}
	return s.node, nil
}

func (s *stage) run(ctx context.Context) {
	defer close(s.node.Downstream)
	defer s.tasks.Wait()
	for {
		e, ok := s.node.Receive(ctx)
		if !ok {
			return
		}
		req, ok := e.(types.EventDecisionRequest)
		if !ok {
			continue
		}
		// 判定を待つ間も次の依頼を受け取れるよう、API の呼び出しは並行して行う。古い依頼の結果は会話の流れが捨てる。
		s.tasks.Add(1)
		go func() {
			defer s.tasks.Done()
			choice := s.decide(ctx, s.quiet(time.Now()), req.SpeechPaused)
			// 相手にする発話なら、会話の時計を進める。独り言などで時計を進めると、会話が続いているとみなしてしまうため。
			if choice != types.DecisionIgnore {
				s.mu.Lock()
				s.lastActive = time.Now()
				s.mu.Unlock()
				s.emit(ctx, types.EventConversationActive{})
			}
			s.emit(ctx, types.EventDecision{Decision: types.Decision{TurnID: req.TurnID, GenerationID: req.GenerationID, Choice: choice}})
		}()
	}
}

func (s *stage) emit(ctx context.Context, e types.Event) {
	select {
	case s.node.Downstream <- e:
	case <-ctx.Done():
	}
}

// quiet は、時間が空いたあとの発話かを、振り分けに伝える1行で返す。空いていなければ空文字を返す。
//
// 前の会話から時間が空いたあとの短い発話は、アシスタントへの呼びかけでないことが多い。
// そこで、前に相手にした発話から QuietAfter 以上空いていたら、そのことを伝え、独り言とみなしやすくする。
// 半覚醒（まどろみモードでタップしたあと）は、呼ばれたと分かっているので当てはめない。
func (s *stage) quiet(now time.Time) string {
	if s.cfg.WakeMode != nil && s.cfg.WakeMode.Snapshot().Awake {
		return ""
	}
	s.mu.Lock()
	last := s.lastActive
	s.mu.Unlock()
	// 起動してからまだ相手にした発話がなければ、どれだけ空いたかは分からないが、空いているものとして扱う。
	if last.IsZero() {
		return "[前のやりとりから時間が空いています]"
	}
	if elapsed := now.Sub(last); elapsed >= s.cfg.QuietAfter {
		return fmt.Sprintf("[前のやりとりから%d分空いています]", int(elapsed.Minutes()))
	}
	return ""
}

// decide は判定する。API が失敗したときや答えを拒否したときは、頭脳AIに任せる。
// 頭脳AIなら自分宛てでない発話にも短い相槌で締められるので、無言のまま止まるより安全なため。
// quiet は、時間が空いたあとの発話なら、そのことを伝える1行（空いていなければ空文字）。
// paused は、この発話の話し始めで、アシスタントの発話を途中で一時停止したか。
func (s *stage) decide(ctx context.Context, quiet string, paused bool) types.DecisionChoice {
	started := time.Now()
	var notes []string
	if quiet != "" {
		notes = append(notes, quiet)
	}
	if paused {
		notes = append(notes, pausedNote)
	}
	answer, err := s.call(ctx, s.input(), notes)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("decision: 判定に失敗したため頭脳AIに任せます: %v", err)
			s.emit(ctx, types.EventConversationInput{ConversationInput: types.ConversationInput{ModelAlreadyKnows: true, Record: types.ConversationRecord{
				ID: "decision/error/" + uuid.NewString(), Role: types.RoleSystem, Source: "decision",
				Text: "判定AIのAPI呼び出しに失敗したため、頭脳AIに任せます。", Error: err.Error(), CreatedAt: time.Now(),
			}}})
		}
		return types.DecisionDelegate
	}
	choice := types.DecisionChoice(answer.choice)
	switch choice {
	case types.DecisionRespond, types.DecisionDelegate, types.DecisionWait, types.DecisionIgnore:
	default:
		log.Printf("decision: 想定外の判定 %q のため頭脳AIに任せます", answer.choice)
		choice = types.DecisionDelegate
	}
	switch {
	// 時間が空いたあとで判定に迷っているときは、応答しない。独り言に応答するより、言い直してもらうほうが困らないため。
	case answer.confidence < lowConfidence && quiet != "" && choice != types.DecisionIgnore:
		log.Printf("decision: 判定 %s は confidence が低く、時間が空いたあとの発話なので応答しません", choice)
		choice = types.DecisionIgnore
	// 判定に迷っているときは頭脳AIに任せる。頭脳AIなら、聞き流してよい発話にも短い相槌で締められるため。
	case answer.confidence < lowConfidence && quiet == "" && choice != types.DecisionDelegate:
		log.Printf("decision: 判定 %s は confidence が低いため頭脳AIに任せます", choice)
		choice = types.DecisionDelegate
	}
	// 振り分けの精度と待ち時間を後から確かめられるよう、確率・所要時間・キャッシュの効き具合を残す。
	log.Printf("decision: 判定=%s confidence=%.2f 確率=%s 時間の空き=%q 一時停止=%t 所要=%s 入力=%d（キャッシュ=%d、書き込み=%d）", choice, answer.confidence, answer.probabilities, quiet, paused, time.Since(started).Round(time.Millisecond), answer.inputTokens, answer.cachedTokens, answer.cacheWriteTokens)
	return choice
}

// pausedNote は、話している途中で一時停止したことを振り分けに伝える1行。
// 会話には送り終えた部分しか agent の行として残らず、途中で止まったのか話し終えたのかを会話から見分けられないため、別に伝える。
const pausedNote = "[音声で話すAIは、話している途中で一時停止しています]"

// lowConfidence は、判定に迷っているとみなす confidence。これより低ければ頭脳AIに任せる。値は本番ログを見て決めた目安。
const lowConfidence = 0.5

// currentSession は、履歴のうち、Realtime の今のセッション（最後のセッション開始の目印より後）の記録だけを返す。
// 音声AIと同じ期間を渡す。通知など、振り分けには見えても音声AIには渡さない記録も含む。
// 目印がまだなければ（このしくみを入れる前の履歴）、すべてを返す。
func currentSession(records []types.ConversationRecord) []types.ConversationRecord {
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].Source == types.SessionStartSource {
			return records[i+1:]
		}
	}
	return records
}

// input は Decisions API に渡す会話を、キャッシュの境目で区切った部分に分けて返す。
// 今回の発話は記録係が保存済みなので、履歴の最後のユーザーの行に入っている。
//
// Decisions API の既定のキャッシュは境目が入力の末尾に1つだけで、入力全体が前回と同じときしか当たらない。
// 会話の履歴は末尾に増えていくので、境目を明示し、前回の入力の末尾と今回の入力の末尾の2か所に置く。
// 前回の末尾の境目で前回書き込んだ分に当たり、今回の末尾の境目で次回のために書き込む（実 API で確認済み）。
func (s *stage) input() []string {
	full := conversation.RestoreContext(currentSession(s.cfg.History.Snapshot()), nil)
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := s.previous
	s.previous = full
	// 古い履歴がメモリ化されて先頭が変わったときは、前回の分には当たらないので、末尾にだけ境目を置く。
	if previous != "" && len(full) > len(previous) && strings.HasPrefix(full, previous) {
		return []string{previous, full[len(previous):]}
	}
	return []string{full}
}

const questionInstructions = `あなたは家庭用の音声アシスタントの振り分け役です。音声で話すAIはツールを持ちません。今の会話セッションのやりとりは参照できますが、振り分け用の履歴にあるセンサー通知やツールの実行結果がそのまま届くわけではありません。
会話の中でいちばん新しいユーザー（user）の発話について、求められている行為で担当を選んでください。挨拶・感想への短い返事や、既存の文章の再開・繰り返しは respond、質問への情報回答・説明・判断・操作は delegate です。履歴に答えがあっても、それを根拠に respond にしないでください。
発話の言葉の形だけで選ばず、直前のやりとりを踏まえてユーザーが何を求めているかで選んでください。同じ言葉でも、直前のやりとりによって意味が変わります。
会話には頭脳AIの読み上げ本文と補足（background(brain) の行）も含まれます。音声で話すAIはこれを短いやりとりや既存の文章の再開・繰り返しに使えます。文章の新しい説明や、資料からまだ読んでいない部分を取得する依頼は delegate です。
音声は自動で文字起こししているため、聞き取りの誤りや、物音・テレビ・ほかの人の声が混ざることがあります。
相槌（「うん」「なるほど」など）の選び方は、ユーザーが聞きたい続きや答えを捨てないためのものです。
ユーザーが話し始めると、音声で話すAIの発話（読み上げ）はその位置で一時停止します。頭脳AIは、任された依頼の答えをそのまま用意し続けます。
あなたが ignore か wait を選ぶと、止めていた発話は止めた位置から続き、頭脳AIの答えもできあがりしだい伝わります。
respond か delegate を選ぶと、止めていた発話の残りと、頭脳AIが用意中の答えは捨てられ、今回の発話への応答が新しく作られます。
会話には、音声で話すAIが実際に話し終えた部分だけが agent の行として残ります。発話の途中で止まったときは、会話の最後に「[音声で話すAIは、話している途中で一時停止しています]」の行が付きます。この行があれば、agent の行が区切りのよいところで終わっていても、続きがまだあります。
このため、話している途中や、頭脳AIの答えを待っている間の相槌に respond や delegate を選ぶと、続きや答えを捨てて、言い直しや考え直しになってしまいます。
そこで、新しい依頼や話題を含まない相槌には ignore を選んでください。話している途中でも話し終えたあとでも、ignore を選べば続きはそのまま伝わり、話し終えていれば何も起きません。ただし、agent の最後の発話が質問や提案だったときの返事は、相槌ではなく答えなので、この限りではありません。
会話の最後に「[前のやりとりから時間が空いています]」のような行があれば、前の会話から時間が空いたあとの発話です。このときは独り言であることが多いので、短くて、アシスタントへの呼びかけや依頼らしくない発話（「あー疲れた」「どこ置いたっけ」など）は ignore を選んでください。はっきりした依頼や呼びかけ（「明日の天気は？」など）は、今までどおり選んでください。直前にアシスタントが自分から話していた（スケジュールの知らせなど）ときは、それへの返事なので独り言とみなさないでください。

例（会話の終わりの部分と、選ぶもの）:
- agent「エアコンをつけましょうか？」→ user「そうして」: delegate（提案された操作を進めてほしい）
- agent「この記事の続きも調べましょうか？」→ user「うん」: delegate（提案された調べものを進めてほしい）
- agent「今日は寒かったですか？」→ user「うん」: respond（質問への答えで、操作や調べものは要らない）
- agent「明日は雨の予報です。」→ user「うん」: ignore（答えを伝え終えたあとの相槌で、返事は要らない）
- agent「明日は雨の予報です。」→ user「じゃあ傘いるね」: respond（新しい情報回答を求めず、感想に短く返す）
- agent「10時から会議があるよ」→ user「場所どこだっけ」: delegate（履歴に場所があっても、予定の情報を答える依頼）
- agent が文章の音読を中断 → user「続けて」: respond（既にある文章の続きの読み上げ）
- user「来週の予定は？」→ agent「確認しますね」→ user「うん」: ignore（頭脳AIが用意中の答えが、そのまま伝わる）
- agent「来週の予定は3件あります。」→ user「うん」→「[音声で話すAIは、話している途中で一時停止しています]」の行: ignore（止めていた続きが、そのまま流れる）`

var choices = []map[string]any{
	{"value": string(types.DecisionRespond), "description": "挨拶・お礼・感想への短い返事など、その場の短いやりとり。または、既にある文章を『続けて』『もう一回』などで再開・繰り返す依頼。質問への情報回答、説明、判断、操作は含まない。"},
	{"value": string(types.DecisionDelegate), "description": "質問への情報回答、説明、判断・提案、調べもの、操作を求める発話。履歴や補足に答えがあってもこちらを選ぶ。家電・画面の操作、予定・天気・スケジュール・メモリの確認、資料の新しい箇所の取得・説明を含む。アシスタントが提案した操作や調べものを進めてほしいという返事も含む。迷う場合もこれを選ぶ。"},
	{"value": string(types.DecisionWait), "description": "「えっと」「うーん」のように話し始めただけで、自分への依頼の続きがありそうな発話。"},
	{"value": string(types.DecisionIgnore), "description": "物音、テレビやほかの人の声、独り言、意味の通らない断片など、自分への依頼ではない入力。前のやりとりから時間が空いたあとの、短くて呼びかけや依頼らしくない発話も含む。新しい依頼や話題を含まない相槌も含む（話している途中・話し終えたあと・頭脳AIの答えを待っている間のどれでも。止めていた続きや答えはそのまま伝わる）。ただし、アシスタントの最後の発話が質問や提案だったときの返事は含まない。ユーザーが待つよう明示した場合も含む。"},
}

type answer struct {
	choice                                      string
	confidence                                  float64
	probabilities                               string
	inputTokens, cachedTokens, cacheWriteTokens int
}

// call は Decisions API を呼ぶ。notes（時間が空いたことや、一時停止したことを伝える行）は、会話の後ろに足す。
// 毎回変わりうるので、キャッシュの境目は置かない（次の呼び出しの入力の先頭とそろわないため）。
func (s *stage) call(ctx context.Context, parts []string, notes []string) (answer, error) {
	content := make([]map[string]any, 0, len(parts)+len(notes))
	for _, part := range parts {
		content = append(content, map[string]any{"type": "input_text", "text": part, "prompt_cache_breakpoint": map[string]any{"mode": "explicit"}})
	}
	for _, note := range notes {
		content = append(content, map[string]any{"type": "input_text", "text": note})
	}
	payload := map[string]any{
		"model":                s.cfg.Model,
		"input":                []map[string]any{{"role": "user", "content": content}},
		"prompt_cache_options": map[string]any{"mode": "explicit", "ttl": "30m"},
		"questions": []map[string]any{{
			"type": "choice", "name": "turn", "instructions": questionInstructions, "choices": choices,
		}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return answer{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.Endpoint, bytes.NewReader(body))
	if err != nil {
		return answer{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+s.cfg.APIKey)
	resp, err := s.cfg.Client.Do(httpReq)
	if err != nil {
		return answer{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(resp.Body)
		return answer{}, openaiapi.ResponseError(resp.Status, msg)
	}
	var decoded struct {
		Answers []struct {
			Type          string          `json:"type"`
			Choice        json.RawMessage `json:"choice"`
			Confidence    float64         `json:"confidence"`
			Probabilities json.RawMessage `json:"probabilities"`
		} `json:"answers"`
		Usage struct {
			InputTokens        int `json:"input_tokens"`
			InputTokensDetails struct {
				CachedTokens     int `json:"cached_tokens"`
				CacheWriteTokens int `json:"cache_write_tokens"`
			} `json:"input_tokens_details"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return answer{}, fmt.Errorf("応答の読み取り: %w", err)
	}
	if len(decoded.Answers) == 0 || decoded.Answers[0].Type != "choice" {
		return answer{}, fmt.Errorf("判定が返りませんでした（拒否を含む）")
	}
	a := decoded.Answers[0]
	var choice string
	if err := json.Unmarshal(a.Choice, &choice); err != nil {
		return answer{}, fmt.Errorf("判定の読み取り: %w", err)
	}
	return answer{choice: choice, confidence: a.Confidence, probabilities: string(a.Probabilities), inputTokens: decoded.Usage.InputTokens, cachedTokens: decoded.Usage.InputTokensDetails.CachedTokens, cacheWriteTokens: decoded.Usage.InputTokensDetails.CacheWriteTokens}, nil
}
