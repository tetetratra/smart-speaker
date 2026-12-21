package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	conversationcontext "github.com/tetetratra/smart-speaker/internal/conversation"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	types "github.com/tetetratra/smart-speaker/internal/types"
)

const DefaultOpenAIEndpoint = "https://api.openai.com/v1/responses"

type OpenAIClientConfig struct {
	Usage      *aiusage.Store
	APIKey     string
	Model      string
	Endpoint   string
	HTTPClient *http.Client
	ImageURLs  func([]types.ConversationInput) (map[string]string, error)
}

type OpenAIClient struct {
	usage     *aiusage.Store
	apiKey    string
	model     string
	endpoint  string
	client    *http.Client
	imageURLs func([]types.ConversationInput) (map[string]string, error)
	// now は今の日時。古くなった記憶を判断する基準として渡す。テストで差し替える。
	now func() time.Time
}

const (
	OperationAdd    = "add"
	OperationUpdate = "update"
	OperationDelete = "delete"
)

// Operation は既存メモリに対する1件の変更操作を表す。
// Action が add のとき TargetID は空、delete のとき Content は空になる。
type Operation struct {
	Action   string `json:"action"`
	TargetID string `json:"target_id"`
	Content  string `json:"content"`
}

// ExistingMemory は抽出時に LLM へ渡す保存済みメモリ。
// ID には store の ID ではなく、LLM が書き写しやすい短い参照番号を入れる。
type ExistingMemory struct {
	ID      string `json:"id"`
	Content string `json:"content"`
	// UpdatedAt は日本時間のRFC3339。古くなって不要になった記憶を見分けるために渡す。
	UpdatedAt string `json:"updated_at,omitempty"`
}

func NewOpenAIClient(cfg OpenAIClientConfig) (*OpenAIClient, error) {
	apiKey := strings.TrimSpace(cfg.APIKey)
	if apiKey == "" {
		return nil, fmt.Errorf("memory openai: API key is required")
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, fmt.Errorf("memory openai: model is required")
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		endpoint = DefaultOpenAIEndpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, fmt.Errorf("memory openai: endpoint is invalid")
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &OpenAIClient{
		usage: cfg.Usage, apiKey: apiKey,
		model:     model,
		endpoint:  endpoint,
		client:    httpClient,
		imageURLs: cfg.ImageURLs,
		now:       time.Now,
	}, nil
}

func (c *OpenAIClient) CreateOperations(ctx context.Context, records []types.ConversationInput, existing []ExistingMemory) ([]Operation, error) {
	conversation := conversationTurns(records)
	if len(conversation) == 0 {
		return nil, nil
	}
	inputJSON, err := encodeOperationInput(c.now(), conversation, existing)
	if err != nil {
		return nil, err
	}
	var content any = inputJSON
	var imageRecords []types.ConversationInput
	for _, record := range records {
		if _, ok := record.Record.(types.ConversationMediaRecord); ok && isMemoryRole(record.Role) {
			imageRecords = append(imageRecords, record)
		}
	}
	if len(imageRecords) > 0 {
		if c.imageURLs == nil {
			return nil, fmt.Errorf("memory openai: 添付画像の読み込み処理が必要です")
		}
		urls, err := c.imageURLs(imageRecords)
		if err != nil {
			return nil, err
		}
		parts := []any{map[string]any{"type": "input_text", "text": inputJSON}}
		content = append(parts, conversationcontext.ImageContent(imageRecords, urls)...)
	}
	payload := map[string]any{
		"model": c.model,
		"input": []map[string]any{
			{"role": "system", "content": memoryOperationInstructions},
			{"role": "user", "content": content},
		},
		"text": memoryOperationTextFormat(),
	}
	text, err := c.createStructuredText(ctx, payload)
	if err != nil {
		return nil, err
	}
	var decoded operationResponse
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		return nil, fmt.Errorf("memory openai: parse operations: %w", err)
	}
	return normalizeOperations(decoded.Operations), nil
}

func (c *OpenAIClient) createStructuredText(ctx context.Context, payload map[string]any) (string, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	var metric aiusage.Call
	if c.usage != nil {
		metric = aiusage.Call{ID: uuid.NewString(), AI: aiusage.Memory, Model: c.model, Group: "memory", Purpose: "memory", Class: aiusage.Ordinary, Status: "pending", Standard: aiusage.StandardEndpoint(c.endpoint)}
		c.usage.Start(metric)
		metric.Status = "failed"
		defer func() { c.usage.Finish(metric) }()
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("memory openai: %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return readOpenAIResponseBody(resp.Body, &metric)
}

// RetentionCriteria は、長期記憶に残す価値があるかの判断基準。
// 古い会話の抽出と、会話中にメモリを操作するツール（tool.go）で共有する。
const RetentionCriteria = `次回以降の会話で、ユーザーの状況を理解したり、相談の続きを進めたりするために役立つ情報を積極的に記憶の候補にしてください。一度の会話で分かったことも対象です。数週間後も変わらない情報に限定しません。

保存してよいもの:
- プロフィール、好き嫌い、関心、習慣や生活リズム
- 取り組んでいること、目標、困りごと、制約
- ユーザーが採用・確認した決定や解決策と、その理由
- 進行中の相談、進捗、未解決のこと、次に行うこと。未確定の内容は未確定のまま記録する
- アシスタントの応答や支援の仕方についての希望、作業の決まり
開発・動作確認・テストの話も一律に除外せず、今後の支援に役立つ内容を候補にしてください。

根拠と保存しないもの:
- ユーザーが述べた情報、またはユーザーが採用・確認した内容を根拠にしてください。アシスタントの提案だけを決定済みとして保存しないでください
- 一度質問したことだけを根拠に、好みや習慣、繰り返す利用傾向を断定しないでください
- 単なる操作の実行記録や、その場で答えれば終わる天気の問い合わせなど、次回以降の支援に役立つ情報がない内容は保存しないでください
- システムの設定から既に分かる情報、会話ログの生コピー、秘密情報は保存しないでください`

// ContentStyle は、長期記憶の本文の書き方。
// 古い会話の抽出と、会話中にメモリを操作するツール（tool.go）で共有する。
// 「ユーザーは」で始めるよう一律に指示していたころ、決まりまで「ユーザーは〜してほしい」と不自然に書かれたため、内容で書き方を分ける。
const ContentStyle = `1件につき1つの話題を、短い自然文で書いてください。書き方は内容によって分けます。
- ユーザー自身のこと（プロフィール、好き嫌い、習慣など）は、「ユーザーは」か「ユーザーの」で始めます。
- 応答の仕方や作業の決まりは、あなたがすることとして「〜ときは、〜する」「〜する」の形で書きます。「ユーザーは〜してほしい」「ユーザーは〜を希望している」とは書かず、「ユーザーは」「アシスタントは」などの主語も付けません。
- その場限りの情報（特定の日の天気や用事など）も、主語を付けずに書きます。
良い例:
- ユーザーは横浜に住んでいる
- ユーザーの長女の誕生日は5月3日
- ユーザーは朝に紅茶を飲む
- 天気を調べるとき、場所の指定がなければ横浜の天気を答える
- 説明するときは、ホワイトボードに書きながら音声でも説明する
- 返答は短くし、要点だけを話す
- 2026-05-03の横浜の天気は晴れ
悪い例:
- ユーザーは天気を聞いたとき、場所の指定がなければ横浜の天気を答えてほしい（→ 天気を調べるとき、場所の指定がなければ横浜の天気を答える）
- ユーザーは返答を短くしてほしいと希望している（→ 返答は短くする）`

const memoryOperationInstructions = `あなたはスマートスピーカーの長期記憶を管理します。
入力 JSON の now（今の日時）、conversation（ユーザーとアシスタントの会話）、existing_memories（保存済みの長期記憶。updated_at は最後に書き換えた日時）を読み、長期記憶に対する変更操作だけを operations として出力してください。

## 保存する価値の判断基準
` + RetentionCriteria + `

この自動抽出では、上の基準に当たる新しい情報や補足を、ユーザーが「覚えて」と言っていなくても保存してください。保存する件数の目標は設けません。
直近のニュースや天気について交わした話など、近いうちにまた役立つ内容は、何を話したかを短く残してください。定型の天気の読み上げや、照明・テレビ・エアコンなどを一度操作しただけの記録は残しません。
会話で画像を共有した場合も、後で尋ねられそうなら、共有した日時・分かる範囲の概要・話した要点を残してください。画像データは保存しません。画像だけから場所や人物などを断定せず、分からないことは補いません。
追加・更新・削除する記憶がなければ、operations を空配列にしてください。

ユーザーが「覚えておいて」と明示した内容は、上の基準にかかわらず保存してください。ただしパスワード、暗証番号、カード番号などの秘密情報は保存しないでください。「忘れて」と言われた内容は delete してください。
アシスタントが「覚えておこうか？」などと保存を提案し、ユーザーが断った内容は保存しないでください。

## 操作
- add: existing_memories にない新しい事実を追加します。target_id は空文字にしてください。
- update: existing_memories の記憶が変わった・補足されたとき、target_id の記憶を content で置き換えます。既存の記憶の続報は add ではなく update にしてください。同じ話題でも、別の日時の出来事を上書きしないでください。好みや状況が別のものに変わった場合も、delete ではなく新しい内容への update にしてください。
- delete: ユーザーが「もう当てはまらない」「間違っている」「忘れて」と言い、置き換える内容がない記憶を target_id で削除します。下の「不要になった記憶の削除」に当たる記憶も削除します。content は空文字にしてください。
- existing_memories と同じ内容を言い換えて add しないでください。
- target_id には existing_memories の id をそのまま使ってください。1つの記憶に対する操作は1件までにしてください。

## 不要になった記憶の削除
今回話題に出なかった記憶も見直してください。過去のニュースや天気、一度きりの済んだ用事は1週間程度、画像について話した軽い出来事や雑談は1か月程度を見直しの目安にします。目安を過ぎたことだけで削除せず、続きが見込まれず、参照する価値がなくなったものだけを削除します。
経過日数の基準は、分かるなら記録した出来事の日付、分からなければ updated_at です。今後の予定、毎年の誕生日や記念日、大事な好みや決定とその理由、継続中の相談・課題・約束は、古さだけを理由に削除しません。

繰り返された古い軽い話題は、日時の細部を残すよりも、年月や期間が分かる短い要約に統合してください。例えば同じ月に何度も食事の話をしたなら「2026年10月は外食の店選びをよく話題にした」とします。根拠のない件数は書きません。
- 十分な要約がまだ existing_memories にない場合は、別の記憶として add するか、既存の要約を update するだけにしてください。その抽出では統合を理由に統合元を update・delete しません。
- 次の抽出以降で、今回の入力の existing_memories に要約が保存済みであり、統合元の要点がその要約に残っていると確認できた場合だけ、重複する古い記憶を delete できます。その要約を今回さらに update・delete する場合や、要点が欠けている場合は元を残します。

## content の書き方
` + ContentStyle + `
- 出来事や相談の経緯に意味のある日付・時刻が分かれば残してください。画像を共有した日時には、その記録の created_at（日本時間）を使います。出来事の時刻が分からなければ、会話の時刻で代用したり推測したりしません。
- 「今日」「来月」などの相対的な日付は、対応する会話の created_at を基準に絶対日付で書いてください。決定や進捗には理由も含めます。

## 出力例
- 新しい好みを聞いた場合:
  {"action": "add", "target_id": "", "content": "ユーザーは雨の日に頭痛が出やすい"}
- 継続して相談したい目標を聞いた場合:
  {"action": "add", "target_id": "", "content": "ユーザーは自宅の作業環境を改善したく、机の配置を検討中"}
- 提案をユーザーが採用した場合:
  {"action": "add", "target_id": "", "content": "作業環境の改善では、まず机の配置を変えて動線を確認してから家具を買う方針にした"}
- 引っ越したと聞いた場合（既存: {"id": "1", "content": "ユーザーは東京に住んでいる"}）:
  {"action": "update", "target_id": "1", "content": "ユーザーは横浜に住んでいる"}
- 好みが変わったと聞いた場合（既存: {"id": "2", "content": "ユーザーは朝にコーヒーを飲む"}）:
  {"action": "update", "target_id": "2", "content": "ユーザーは朝に紅茶を飲む"}
- 応答の仕方を頼まれた場合（「天気は、特に言わなければ横浜で調べて。覚えておいて」）:
  {"action": "add", "target_id": "", "content": "天気を調べるとき、場所の指定がなければ横浜の天気を答える"}
- 「もう猫は飼っていない」と聞いた場合（既存: {"id": "3", "content": "ユーザーは猫を飼っている"}）:
  {"action": "delete", "target_id": "3", "content": ""}
- 日時の分かる会話:
  {"action": "add", "target_id": "", "content": "2026-11-07 18:10に山の写真を共有し、地形を手がかりに撮影場所を相談した（場所は未確定）"}
- 「エアコンつけて」「つけたよ」だけの会話:
  operations: []`

// 会話の日時はサーバーのタイムゾーンに依存せず日本時間で渡す。
var japanLocation = time.FixedZone("Asia/Tokyo", 9*60*60)

type conversationTurn struct {
	Role      string   `json:"role"`
	Text      string   `json:"text"`
	CreatedAt string   `json:"created_at,omitempty"`
	Images    []string `json:"images,omitempty"`
}

type operationInput struct {
	Now              string             `json:"now"`
	ExistingMemories []ExistingMemory   `json:"existing_memories"`
	Conversation     []conversationTurn `json:"conversation"`
}

// conversationTurns はユーザーの発話・投稿とアシスタントの発話だけを残す。
// ツール呼び出し・結果や system メッセージは、ユーザー自身の事実ではないため抽出に渡さない。
func conversationTurns(records []types.ConversationInput) []conversationTurn {
	turns := make([]conversationTurn, 0, len(records))
	for _, record := range records {
		role := strings.TrimSpace(record.Role)
		if !isMemoryRole(role) {
			continue
		}
		text := strings.TrimSpace(record.TextRecord().Text)
		turn := conversationTurn{Role: role, Text: text}
		if media, ok := record.Record.(types.ConversationMediaRecord); ok {
			turn.Images = []string{media.MediaID}
		} else if text == "" {
			continue
		}
		if !record.CreatedAt.IsZero() {
			turn.CreatedAt = record.CreatedAt.In(japanLocation).Format(time.RFC3339)
		}
		turns = append(turns, turn)
	}
	return turns
}

func isMemoryRole(role string) bool {
	return role == types.RoleUser || role == types.RoleUserPost || role == types.RoleAgent
}

func encodeOperationInput(now time.Time, conversation []conversationTurn, existing []ExistingMemory) (string, error) {
	if existing == nil {
		existing = []ExistingMemory{}
	}
	raw, err := json.Marshal(operationInput{Now: now.In(japanLocation).Format(time.RFC3339), ExistingMemories: existing, Conversation: conversation})
	if err != nil {
		return "", fmt.Errorf("memory openai: encode operation input: %w", err)
	}
	return string(raw), nil
}

func memoryOperationTextFormat() map[string]any {
	return map[string]any{
		"format": map[string]any{
			"type":   "json_schema",
			"name":   "memory_operations",
			"strict": true,
			"schema": memoryOperationSchema(),
		},
	}
}

func memoryOperationSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"operations": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"action": map[string]any{
							"type": "string",
							"enum": []string{OperationAdd, OperationUpdate, OperationDelete},
						},
						"target_id": map[string]any{"type": "string"},
						"content":   map[string]any{"type": "string"},
					},
					"required":             []string{"action", "target_id", "content"},
					"additionalProperties": false,
				},
			},
		},
		"required":             []string{"operations"},
		"additionalProperties": false,
	}
}

type operationResponse struct {
	Operations []Operation `json:"operations"`
}

type openAIResponseBody struct {
	ID, Model   string
	ServiceTier string             `json:"service_tier"`
	Usage       *aiusage.Usage     `json:"usage"`
	OutputText  string             `json:"output_text"`
	Output      []openAIOutputItem `json:"output"`
	Error       *openAIError       `json:"error"`
}

type openAIError struct {
	Message string `json:"message"`
}

type openAIOutputItem struct {
	Content []openAIOutputContent `json:"content"`
}

type openAIOutputContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func readOpenAIResponseBody(r io.Reader, metric *aiusage.Call) (string, error) {
	var body openAIResponseBody
	if err := json.NewDecoder(r).Decode(&body); err != nil {
		return "", err
	}
	metric.Usage, metric.ProviderID = body.Usage, body.ID
	if body.Model != "" {
		metric.Model = body.Model
	}
	if body.ServiceTier != "" && body.ServiceTier != "default" && body.ServiceTier != "standard" {
		metric.Standard = false
	}
	if body.Error != nil {
		msg := strings.TrimSpace(body.Error.Message)
		if msg == "" {
			msg = "unknown error"
		}
		return "", fmt.Errorf("memory openai: response failed: %s", msg)
	}
	metric.Status = "completed"
	if text := strings.TrimSpace(body.OutputText); text != "" {
		return text, nil
	}
	for _, item := range body.Output {
		for _, content := range item.Content {
			if content.Type != "output_text" {
				continue
			}
			if text := strings.TrimSpace(content.Text); text != "" {
				return text, nil
			}
		}
	}
	metric.Status = "invalid"
	return "", fmt.Errorf("memory openai: response text is empty")
}

// normalizeOperations は action ごとの必須項目を満たさない操作を捨てる。
func normalizeOperations(operations []Operation) []Operation {
	out := make([]Operation, 0, len(operations))
	for _, operation := range operations {
		action := strings.ToLower(strings.TrimSpace(operation.Action))
		targetID := strings.TrimSpace(operation.TargetID)
		content := strings.TrimSpace(operation.Content)
		var normalized Operation
		switch {
		case action == OperationAdd && content != "":
			normalized = Operation{Action: action, Content: content}
		case action == OperationUpdate && content != "" && targetID != "":
			normalized = Operation{Action: action, TargetID: targetID, Content: content}
		case action == OperationDelete && targetID != "":
			normalized = Operation{Action: action, TargetID: targetID}
		default:
			continue
		}
		out = append(out, normalized)
	}
	return out
}
