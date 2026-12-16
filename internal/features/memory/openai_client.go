package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	conversationcontext "github.com/tetetratra/smart-speaker/internal/conversation"
	types "github.com/tetetratra/smart-speaker/internal/types"
)

const DefaultOpenAIEndpoint = "https://api.openai.com/v1/responses"

type OpenAIClientConfig struct {
	APIKey     string
	Model      string
	Endpoint   string
	HTTPClient *http.Client
	ImageURLs  func([]types.ConversationRecord) (map[string]string, error)
}

type OpenAIClient struct {
	apiKey    string
	model     string
	endpoint  string
	client    *http.Client
	imageURLs func([]types.ConversationRecord) (map[string]string, error)
	// now は今の日時。古くなった記憶を判断する基準として渡す。テストで差し替える。
	now func() time.Time
}

const (
	OperationAdd    = "add"
	OperationUpdate = "update"
	OperationDelete = "delete"
	OperationMerge  = "merge"
)

// Operation は既存メモリに対する変更操作を表す。
// MergeIDs は merge で要約に含める、TargetID 以外の記憶。
type Operation struct {
	Action   string   `json:"action"`
	TargetID string   `json:"target_id"`
	Content  string   `json:"content"`
	MergeIDs []string `json:"merge_ids"`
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
		apiKey:    apiKey,
		model:     model,
		endpoint:  endpoint,
		client:    httpClient,
		imageURLs: cfg.ImageURLs,
		now:       time.Now,
	}, nil
}

func (c *OpenAIClient) CreateOperations(ctx context.Context, records []types.ConversationRecord, existing []ExistingMemory) ([]Operation, error) {
	conversation := conversationTurns(records)
	if len(conversation) == 0 {
		return nil, nil
	}
	inputJSON, err := encodeOperationInput(c.now(), conversation, existing)
	if err != nil {
		return nil, err
	}
	var content any = inputJSON
	var imageRecords []types.ConversationRecord
	for _, record := range records {
		if (record.Role == types.RoleUser || record.Role == types.RoleAgent) && len(record.Images) > 0 {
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

	resp, err := c.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("memory openai: %s: %s", resp.Status, strings.TrimSpace(string(msg)))
	}
	return readOpenAIResponseBody(resp.Body)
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
長期的な好みだけでなく、数日内に話の続きをしそうな小さな出来事も記憶します。例えば、調べたニュースの要点や「今日は一段と寒かった」といった日付のある気づきです。単発の照明・テレビ・エアコン操作や、会話につながらない定型の天気読み上げは、後から役立つ情報がない限り保存しません。
後から尋ねられそうな画像を共有されたら、添付の日時、分かる範囲の概要、その画像について話した要点を短く記憶します。本文のない添付も対象です。画像そのものや画像データは記憶せず、画像だけから場所や人物などを断定しません。詳しい内容は日時や話題から過去の会話を検索できます。
追加・更新・整理する記憶がなければ、operations を空配列にしてください。

ユーザーが「覚えておいて」と明示した内容は、上の基準にかかわらず保存してください。ただしパスワード、暗証番号、カード番号などの秘密情報は保存しないでください。「忘れて」と言われた内容は delete してください。
アシスタントが「覚えておこうか？」などと保存を提案し、ユーザーが断った内容は保存しないでください。

## 操作
- add: existing_memories にない新しい事実を追加します。target_id は空文字にしてください。
- update: existing_memories の記憶が変わった・補足されたとき、target_id の記憶を content で置き換えます。既存の記憶の続報は add せず update してください。別の日の出来事は同じ話題というだけで上書きしません。好みや状況が別のものに変わった場合も、delete ではなく新しい内容への update にしてください。
- delete: ユーザーが「もう当てはまらない」「間違っている」「忘れて」と言い、置き換える内容がない記憶を target_id で削除します。下の「不要になった記憶の削除・統合」に当たる記憶も削除します。content は空文字にしてください。
- merge: 古い複数の軽い記憶を1件の期間要約にまとめます。残す記憶の id を target_id、要約を content、それ以外の統合元の id を merge_ids に入れます。統合するときは独立した update や delete を出さず、merge だけを出します。merge 以外では merge_ids は空配列にしてください。
- existing_memories と同じ内容を言い換えて add しないでください。
- target_id には existing_memories の id をそのまま使ってください。target_id や merge_ids に指定した記憶は、同じ応答の他の操作に指定しないでください。

## 不要になった記憶の削除・統合
今の話題とは別に、保存済みの記憶も見直してください。ただ古いだけでは消さず、日付と内容から現在・今後に必要かを判断します。
- ニュースやその日の天気・完了した用事など、鮮度の短い情報は1週間程度が目安です。続きがなさそうで役割を終えたものだけを削除します。
- 写真を見ながら話した軽い出来事や雑談など、もう少し先に話が続きそうなものは1か月程度が目安です。古くなった同種の記憶が複数あれば、年月や期間と話題が分かる短い要約に統合します。例えば、ある月にご飯の話を何度もしたなら「2026年10月は外食の店選びをよく話題にした」とします。件数など、分からないことは足しません。
- 時間を数えるときは、分かるなら記録した出来事の日付を使い、分からなければ updated_at を目安にします。日付不明で判断がつかなければ残します。
- 今後の予定、毎年の誕生日・記念日、長期的な好み、決定と理由、継続中の相談・課題・約束は、古さだけを理由に削除・統合しません。要約を残す意味がある軽い話題は、削除より先に統合を検討してください。

## content の書き方
` + ContentStyle + `
- 「今日」「来月」などの相対的な日時は、会話の created_at を基準に絶対日付で書いてください。
- 決定や進捗には意味のある日付と理由を、画像の共有にはその日時を含めてください。

## 出力例
- 継続して相談したい目標:
  {"action": "add", "target_id": "", "content": "ユーザーは自宅の作業環境を改善したく、机の配置を検討中", "merge_ids": []}
- 日付のある短い出来事:
  {"action": "add", "target_id": "", "content": "2026-11-07は一段と寒く、暖房を使い始める話をした", "merge_ids": []}
- 添付画像のある相談:
  {"action": "add", "target_id": "", "content": "2026-11-07 18:10に山の写真を共有し、地形を手がかりに撮影場所を相談した（場所は未確定）", "merge_ids": []}
- 好みが変わった場合:
  {"action": "update", "target_id": "2", "content": "ユーザーは朝に紅茶を飲む", "merge_ids": []}
- 「もう猫は飼っていない」と聞いた場合:
  {"action": "delete", "target_id": "3", "content": "", "merge_ids": []}
- 10月の軽い外食の雑談（記憶4、5、6）を要約する場合:
  {"action": "merge", "target_id": "4", "content": "2026年10月は外食の店選びをよく話題にした", "merge_ids": ["5", "6"]}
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

// conversationTurns はユーザーとアシスタントの発話だけを残す。
// ツール呼び出し・結果や system メッセージは、ユーザー自身の事実ではないため抽出に渡さない。
func conversationTurns(records []types.ConversationRecord) []conversationTurn {
	turns := make([]conversationTurn, 0, len(records))
	for _, record := range records {
		role := strings.TrimSpace(record.Role)
		if role != types.RoleUser && role != types.RoleAgent {
			continue
		}
		text := strings.TrimSpace(record.Text)
		if text == "" && len(record.Images) == 0 {
			continue
		}
		turn := conversationTurn{Role: role, Text: text}
		for _, image := range record.Images {
			turn.Images = append(turn.Images, image.ID)
		}
		if !record.CreatedAt.IsZero() {
			turn.CreatedAt = record.CreatedAt.In(japanLocation).Format(time.RFC3339)
		}
		turns = append(turns, turn)
	}
	return turns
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
							"enum": []string{OperationAdd, OperationUpdate, OperationDelete, OperationMerge},
						},
						"target_id": map[string]any{"type": "string"},
						"content":   map[string]any{"type": "string"},
						"merge_ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					},
					"required":             []string{"action", "target_id", "content", "merge_ids"},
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
	OutputText string             `json:"output_text"`
	Output     []openAIOutputItem `json:"output"`
	Error      *openAIError       `json:"error"`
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

func readOpenAIResponseBody(r io.Reader) (string, error) {
	var body openAIResponseBody
	if err := json.NewDecoder(r).Decode(&body); err != nil {
		return "", err
	}
	if body.Error != nil {
		msg := strings.TrimSpace(body.Error.Message)
		if msg == "" {
			msg = "unknown error"
		}
		return "", fmt.Errorf("memory openai: response failed: %s", msg)
	}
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
		case action == OperationMerge && targetID != "" && content != "" && len(operation.MergeIDs) > 0:
			normalized = Operation{Action: action, TargetID: targetID, Content: content, MergeIDs: make([]string, len(operation.MergeIDs))}
			for i, ref := range operation.MergeIDs {
				normalized.MergeIDs[i] = strings.TrimSpace(ref)
			}
		default:
			continue
		}
		out = append(out, normalized)
	}
	return out
}
