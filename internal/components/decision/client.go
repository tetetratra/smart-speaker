// Package decision は音声の書き起こしをもとに会話の応答先と定型文を選ぶ。
package decision

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/openaiapi"
)

const Model = "gpt-6-luna"
const Endpoint = "https://api.openai.com/v1/decisions"
const instructions = `あなたは家庭用音声アシスタントの振り分け役。情報を答えたり処理する係ではない。ユーザー宛てではなくアシスタントへ宛てられた発話を対象とする。過去の会話は文脈としてだけ読み、最後のuser発話だけを判定する。

まず宛先を判断する。長時間話していないという通知があり、独り言・自分だけの行動や感想・自問の場合は ignore。呼びかけ、明確な調査や操作の依頼があれば delegate。ただし長時間空いた後の「どこ置いたっけ」「何しようかな」のように自分の記憶や行動を独りで考えている発話は、疑問文でも会話への明確な呼びかけがなければ ignore。テレビ、他人の声、意味不明な会話のない断片は ignore。音声認識が誤ることがある。
次に依頼を判定する。情報回答・計算、判断、操作、繰り返し・読み上げ、資料の説明を求める発話は delegate。追加条件・訂正・別の依頼も delegate。操作への提案直後の承諾（はい、そうして）も delegate。
直前が頭脳AIに委譲済みで、新しい内容がない短い相槌は ignore。読み上げ中も相槌は ignore（続きがそのまま流れる）。一方で直前の雑談や会話AIの質問への答えには自然な固定応答を返す。明示的なお礼（ありがとう等）は相槌とは区別し、respondにする。例:「今日は楽しかった？」→「うん」なら「それはよかったね」等。冗談・雑談への自然な反応と解釈できれば短い固定返答。直前に処理を引き受けた後の時間の質問は wait_progress。どれだけ待つかは約束しない。
固定応答は実行・情報回答・確認済みの意味を含まない。適切な定型文がない場合、相手宛ての新しい依頼なら delegate、相手宛ての意味不明な質問なら uncertain、独り言・断片なら ignore。
例:「あの、その」だけなら ignore。「いい天気だった？」→「うん」なら respond（そうなんだね等）。「調べてみるね」→「うん」なら ignore。「調べようか？」→「うん」なら delegate。テレビのニュース原稿なら ignore。明確な発話がないときは ignore。
`

type Choice struct {
	Value       string `json:"value"`
	Description string `json:"description"`
}
type Pattern struct {
	Choice
	Text string
}

const ackCount = 40

var patterns = []Pattern{
	{Choice{"hello", "こんにちは。：昼の挨拶"}, "こんにちは。"},
	{Choice{"morning", "おはよう。：朝の挨拶"}, "おはよう。"},
	{Choice{"evening", "こんばんは。：夜の挨拶"}, "こんばんは。"},
	{Choice{"welcome_home", "おかえり。：帰宅の挨拶"}, "おかえり。"},
	{Choice{"take_care", "いってらっしゃい。：出発"}, "いってらっしゃい。"},
	{Choice{"goodnight", "おやすみ。：就寝"}, "おやすみ。"},
	{Choice{"thanks", "どういたしまして。：お礼への返事"}, "どういたしまして。"},
	{Choice{"appreciate", "お疲れさま。：仕事などを終えた報告"}, "お疲れさま。"},
	{Choice{"relief", "それはよかったね。：良い出来事・体調がよい"}, "それはよかったね。"},
	{Choice{"great", "いいね。：良い感想・称賛"}, "いいね。"},
	{Choice{"empathy", "それは大変だったね。：苦労の話"}, "それは大変だったね。"},
	{Choice{"rest", "無理しないでね。：疲労や不調をこちらに相談"}, "無理しないでね。"},
	{Choice{"sad", "それはつらかったね。：悲しい報告"}, "それはつらかったね。"},
	{Choice{"interesting", "面白いね。：興味深い話"}, "面白いね。"},
	{Choice{"surprised", "そうだったんだ。：新しい出来事の報告"}, "そうだったんだ。"},
	{Choice{"ack", "そうなんだね。：質問への回答/近況話"}, "そうなんだね。"},
	{Choice{"agree", "そうだね。：意見への同意"}, "そうだね。"},
	{Choice{"understand", "なるほどね。：理由/意見を理解した"}, "なるほどね。"},
	{Choice{"joke", "ふふ、面白いね。：冗談"}, "ふふ、面白いね。"},
	{Choice{"sorry", "ごめんね。：こちらの失敗への指摘、再実行の依頼はdelegate"}, "ごめんね。"},
	{Choice{"no_problem", "気にしないで。：謝罪への返答"}, "気にしないで。"},
	{Choice{"uncertain", "もう少し詳しく教えてくれる？：こちらに向けた意味不明/聞き取り難い発話"}, "もう少し詳しく教えてくれる？"},
	{Choice{"wait_progress", "もう少し待っててね。：処理中に待ち時間を聞く"}, "もう少し待っててね。"},
	{Choice{"call", "うん、どうしたの？：呼びかけだけ"}, "うん、どうしたの？"},
	{Choice{"bye", "またね。：別れの挨拶"}, "またね。"},
	{Choice{"short_yes", "うん。：こちらに向けた話への短い相槌"}, "うん。"},
	{Choice{"short_polite_yes", "はい。：呼びかけや問いへの短い受け答え"}, "はい。"},
	{Choice{"short_received", "了解。：操作依頼ではない単純な連絡を受け取る"}, "了解。"},
	{Choice{"listening_ack", "うんうん。：会話の続きを促す軽い相槌"}, "うんうん。"},
	{Choice{"listening", "聞いてるよ。：聞いているか尋ねられたとき"}, "聞いてるよ。"},
	{Choice{"mild_surprise", "へえ。：意外な情報への軽い驚き"}, "へえ。"},
	{Choice{"congratulations", "おめでとう。：達成やお祝いの報告"}, "おめでとう。"},
	{Choice{"effort", "頑張ったね。：努力や頑張りの報告"}, "頑張ったね。"},
	{Choice{"anticipation", "それは楽しみだね。：楽しみにしていることの話"}, "それは楽しみだね。"},
	{Choice{"trouble", "それは困ったね。：困った出来事の報告で解決依頼はない"}, "それは困ったね。"},
	{Choice{"disappointment", "残念だったね。：期待したことが叶わなかった報告"}, "残念だったね。"},
	{Choice{"take_your_time", "ゆっくりでいいよ。：相手が時間を必要としている"}, "ゆっくりでいいよ。"},
	{Choice{"mutual_thanks", "こちらこそ。：相互のお礼や挨拶"}, "こちらこそ。"},
	{Choice{"some_days", "そういう日もあるよ。：軽い落ち込みやうまくいかない日の話"}, "そういう日もあるよ。"},
	{Choice{"hear_again", "また聞かせてね。：楽しい話や興味深い話が一区切りした"}, "また聞かせてね。"},
	{Choice{"check_request", "確認してみるね。：委譲時：内容確認・予定、状態などの確認"}, "確認してみるね。"},
	{Choice{"research_request", "調べてみるね。：委譲時：情報検索・調査"}, "調べてみるね。"},
	{Choice{"operation_request", "やってみるね。：委譲時：操作・実行依頼。完了は主張しない"}, "やってみるね。"},
	{Choice{"explain_request", "考えてみるね。：委譲時：説明・計算・判断・相談"}, "考えてみるね。"},
	{Choice{"accept_request", "わかったよ。：委譲時：訂正や追加の依頼・その他の受け付け"}, "わかったよ。"},
	{Choice{"schedule_request", "予定を確認するね。：予定や時間の確認"}, "予定を確認するね。"},
	{Choice{"weather_request", "天気を調べるね。：天気や気温などの情報"}, "天気を調べるね。"},
	{Choice{"list_request", "一覧を確認するね。：一覧や登録済みの内容"}, "一覧を確認するね。"},
	{Choice{"image_request", "画像を確認するね。：画像や添付資料の確認"}, "画像を確認するね。"},
	{Choice{"read_request", "読み上げるね。：既存の文章・新しい文章の音読"}, "読み上げるね。"},
	{Choice{"repeat_request", "もう一度確認するね。：繰り返し・やり直しの依頼"}, "もう一度確認するね。"},
	{Choice{"compare_request", "比べてみるね。：複数候補の比較"}, "比べてみるね。"},
	{Choice{"calculate_request", "計算してみるね。：計算や見積もり"}, "計算してみるね。"},
	{Choice{"change_request", "変更内容を確認するね。：設定や条件の変更"}, "変更内容を確認するね。"},
	{Choice{"confirm_request", "確認するね。：事実・状態を確かめる"}, "確認するね。"},
	{Choice{"correction_request", "訂正内容を確認するね。：前の依頼の誤りの訂正"}, "訂正内容を確認するね。"},
	{Choice{"add_request", "その条件も確認するね。：条件や項目の追加"}, "その条件も確認するね。"},
	{Choice{"cancel_request", "取り消しを確認するね。：操作や予定の取り消し"}, "取り消しを確認するね。"},
	{Choice{"save_request", "保存する内容を確認するね。：記録・保存"}, "保存する内容を確認するね。"},
	{Choice{"create_request", "作ってみるね。：成果物や文章を作る"}, "作ってみるね。"},
	{Choice{"organize_request", "整理してみるね。：情報や内容の整理"}, "整理してみるね。"},
	{Choice{"summarize_request", "要点をまとめるね。：要約"}, "要点をまとめるね。"},
	{Choice{"translate_request", "訳してみるね。：翻訳"}, "訳してみるね。"},
	{Choice{"plan_request", "候補を考えてみるね。：提案・計画"}, "候補を考えてみるね。"},
	{Choice{"diagnose_request", "原因を調べるね。：問題や不具合の調査"}, "原因を調べるね。"},
	{Choice{"delegate_short_yes", "うん。：簡単な依頼を短い相槌で受け取る"}, "うん。"},
	{Choice{"delegate_polite_yes", "はい。：依頼への簡潔な受け付け"}, "はい。"},
	{Choice{"delegate_received", "了解。：依頼を受け取ったことだけ伝える"}, "了解。"},
	{Choice{"delegate_understand", "なるほどね。：理由や意図を理解してから委譲"}, "なるほどね。"},
	{Choice{"delegate_wait", "ちょっと待ってね。：答えや処理を用意する前の短い間"}, "ちょっと待ってね。"},
	{Choice{"delegate_hesitate", "ええとね。：回答を考え始める自然な間"}, "ええとね。"},
	{Choice{"delegate_think", "うーん。：考えるのに間が必要な問い"}, "うーん。"},
	{Choice{"delegate_clarified", "そういうことね。：意図や条件を補足されたとき"}, "そういうことね。"},
	{Choice{"delegate_agree", "たしかに。：もっともな指摘や理由を受けて委譲"}, "たしかに。"},
	{Choice{"delegate_curiosity", "それは気になるね。：気になる疑問を受ける"}, "それは気になるね。"},
	{Choice{"delegate_trouble", "それは困ったね。：困り事の相談を受ける"}, "それは困ったね。"},
	{Choice{"delegate_apology", "あ、ごめんね。：こちらの誤りの訂正ややり直しを受ける"}, "あ、ごめんね。"},
	{Choice{"delegate_uncertain", "どうだろうね。：判断が必要で即答できない問い"}, "どうだろうね。"},
	{Choice{"delegate_new_context", "あ、そうなんだ。：新しい事情と依頼を受ける"}, "あ、そうなんだ。"},
	{Choice{"delegate_interest", "面白そうだね。：興味深い案や試みの相談を受ける"}, "面白そうだね。"},
}
var routes = []Choice{
	{"delegate", "情報回答・計算・説明・判断・操作・読み上げ・訂正、新規依頼、提案された操作や調べものへの承諾。固定文では答えられないもの。"},
	{"ignore", "独り言、テレビ・他人、意味不明な断片、返事不要の相槌、すでに委譲済みの依頼への相槌。"},
	{"respond", "アシスタント宛ての挨拶、雑談、感想、質問への返答、処理中の待ち時間への質問。定型文で自然に返せる。"},
}

type Client struct {
	APIKey, Endpoint, Model string
	Instructions            string
	HTTP                    *http.Client
	Phrases                 map[string][]string
}
type Result struct {
	Reply    string
	Delegate bool
	Usage    *aiusage.Usage
}
type question struct {
	Type         string   `json:"type"`
	Name         string   `json:"name"`
	Instructions string   `json:"instructions"`
	Choices      []Choice `json:"choices"`
}

func choices(p []Pattern) []Choice {
	c := make([]Choice, len(p))
	for i, v := range p {
		c[i] = v.Choice
	}
	return c
}
func (c Client) Decide(ctx context.Context, history, notes, transcript string) (Result, error) {
	if strings.TrimSpace(transcript) == "" {
		return Result{}, nil
	}
	url, model := c.Endpoint, c.Model
	if url == "" {
		url = Endpoint
	}
	if model == "" {
		model = Model
	}
	// 前回と共通する履歴の先頭はそのまま、都度変わる注意と今回の発話だけを末尾に置く。
	input := history + "\n" + notes + "\nuser: " + transcript
	rules := instructions
	if extra := strings.TrimSpace(c.Instructions); extra != "" {
		rules += "\n## ユーザーの追加指示（定型選択と上の振り分けルールに反しない範囲で適用）\n" + extra + "\n定型に含まれない内容の回答・操作を必要とする場合は頭脳AIへ委譲する。"
	}
	qs := []question{{"choice", "turn", rules, routes}, {"choice", "reply", "ユーザーの発話への短い日常会話として最も自然な文を選ぶ。", choices(patterns[:len(patterns)-ackCount])}, {"choice", "ack", "依頼を頭脳AIに任せる場合、実行前の受け付けとして最も自然な文を選ぶ。行動を宣言せず、短い相槌・理解・自然な間を使ってもよい。操作が済んだとは伝えない。", choices(patterns[len(patterns)-ackCount:])}}
	body, err := json.Marshal(map[string]any{"model": model, "input": []map[string]any{{"role": "user", "content": []map[string]any{{"type": "input_text", "text": input}}}}, "questions": qs})
	if err != nil {
		return Result{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		raw, _ := io.ReadAll(res.Body)
		return Result{}, openaiapi.ResponseError(res.Status, raw)
	}
	var out struct {
		Answers []struct{ Name, Type, Choice string }
		Usage   *aiusage.Usage
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return Result{}, err
	}
	result := Result{Usage: out.Usage}
	// 振り分けで使う回答だけを検証する。選ばれていない質問への refusal は、
	// 有効な振り分けや一次応答を無効にしない。使用する質問の refusal は受け入れない。
	choice := func(name string) (string, error) {
		var value string
		for _, a := range out.Answers {
			if a.Name != name {
				continue
			}
			if a.Type != "choice" || a.Choice == "" || value != "" {
				return "", fmt.Errorf("判断AIの応答が不正です: %s", name)
			}
			value = a.Choice
		}
		if value == "" {
			return "", fmt.Errorf("判断AIの応答がありません: %s", name)
		}
		return value, nil
	}
	turn, err := choice("turn")
	if err != nil {
		return result, err
	}
	switch turn {
	case "ignore":
		return result, nil
	case "delegate":
		result.Delegate = true
	case "respond":
	default:
		return result, fmt.Errorf("判断AIの振り分けが不正です")
	}
	name := "reply"
	ps := patterns[:len(patterns)-ackCount]
	if result.Delegate {
		name = "ack"
		ps = patterns[len(patterns)-ackCount:]
	}
	selected, err := choice(name)
	if err != nil {
		return result, err
	}
	for _, p := range ps {
		if p.Value == selected {
			result.Reply = p.Text
			if texts := c.Phrases[p.Value]; len(texts) > 0 {
				result.Reply = texts[rand.IntN(len(texts))]
			}
			return result, nil
		}
	}
	return result, fmt.Errorf("判断AIの定型応答が不正です")
}
