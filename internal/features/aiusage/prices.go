package aiusage

// OpenAIの公式グローバルStandard単価（USD / 100万トークン、2026-12-20確認）。
// https://developers.openai.com/api/docs/pricing.md
// 同じ日の旧版とは区別する。保存済み推定額は新しい版で再計算しない。
const rateVersion = "openai-standard-2026-12-20-v2"
const longContextThreshold = 272_000

type tokenRates struct {
	input, output, cached, write30m, write12h float64
}

type responseRates struct {
	short, long tokenRates
	// 短文脈の単価しか確認できない特別構成で、長文脈に短文脈の単価を使わない。
	shortOnly bool
}

var standardResponses = map[string]responseRates{
	// Flagship Standard: 5列は入力、出力、キャッシュ読み取り、書き込み30分、書き込み12時間。
	// 0は単価の公開がない項目。トークンが実際に0の場合にだけ、その項目を無料として扱う。
	"gpt-6.3-astra": {short: tokenRates{8, 40, .40, 10, 20}, long: tokenRates{16, 60, .80, 20, 40}},
	"gpt-6.2-astra": {short: tokenRates{8, 40, .40, 10, 20}, long: tokenRates{16, 60, .80, 20, 40}},
	"gpt-6.2-sol":   {short: tokenRates{2, 10, .10, 2.50, 5}, long: tokenRates{4, 15, .20, 5, 10}},
	"gpt-6.1-sol":   {short: tokenRates{2, 10, .10, 2.50, 5}, long: tokenRates{4, 15, .20, 5, 10}},
	"gpt-6.1-terra": {short: tokenRates{1, 5, .05, 1.25, 2.50}, long: tokenRates{2, 7.50, .10, 2.50, 5}},
	"gpt-6-astra":   {short: tokenRates{10, 50, 1, 12.50, 25}, long: tokenRates{20, 75, 2, 25, 50}},
	"gpt-6-sol":     {short: tokenRates{2, 10, .20, 2.50, 5}, long: tokenRates{4, 15, .40, 5, 10}},
	"gpt-6-luna":    {short: tokenRates{.10, .50, .01, .125, .25}, long: tokenRates{.20, .75, .02, .25, .50}},
	"gpt-5.6-sol":   {short: tokenRates{5, 30, .50, 6.25, 12.50}, long: tokenRates{10, 45, 1, 12.50, 25}},
	"gpt-5.6-terra": {short: tokenRates{2, 12, .20, 2.50, 5}, long: tokenRates{4, 18, .40, 5, 10}},
	"gpt-5.6-luna":  {short: tokenRates{.20, 1.20, .02, .25, .50}, long: tokenRates{.40, 1.80, .04, .50, 1}},
	"gpt-5.5":       {short: tokenRates{input: 5, output: 30, cached: .50}, long: tokenRates{input: 10, output: 45, cached: 1}},
	"gpt-5.5-pro":   {short: tokenRates{input: 30, output: 180, cached: 30}, long: tokenRates{input: 60, output: 270, cached: 60}}, // 公式モデル文書の割引なし
	"gpt-5.4":       {short: tokenRates{input: 2.50, output: 15, cached: .25}, long: tokenRates{input: 5, output: 22.50, cached: .50}},
	"gpt-5.4-pro":   {short: tokenRates{input: 30, output: 180}, long: tokenRates{input: 60, output: 270}},
	"gpt-5.4-mini":  {short: tokenRates{input: .75, output: 4.50, cached: .075}},
	"gpt-5.4-nano":  {short: tokenRates{input: .20, output: 1.25, cached: .02}},
	"gpt-5.2":       {short: tokenRates{input: 1.75, output: 14, cached: .175}},
	"gpt-5.2-pro":   {short: tokenRates{input: 21, output: 168}},
	"gpt-5.1":       {short: tokenRates{input: 1.25, output: 10, cached: .125}},
	"gpt-4.1":       {short: tokenRates{input: 2, output: 8, cached: .50}},
	"gpt-4.1-mini":  {short: tokenRates{input: .40, output: 1.60, cached: .10}},
	"gpt-4o":        {short: tokenRates{input: 2.50, output: 10, cached: 1.25}},
	"gpt-4o-mini":   {short: tokenRates{input: .15, output: .60, cached: .075}},

	// Specialized Standard: Responses向けのモデル利用分。プランの追加料金や利用権限は扱わない。
	"gpt-6-cyber":              {short: tokenRates{20, 100, 2, 25, 50}, long: tokenRates{40, 150, 4, 50, 100}},
	"gpt-5.6-cyber":            {short: tokenRates{12.50, 75, 1.25, 15.625, 31.25}, shortOnly: true},
	"gpt-5.5-cyber-preview":    {short: tokenRates{input: 12.50, output: 75, cached: 1.25}, shortOnly: true},
	"gpt-6-rosalind":           {short: tokenRates{10, 50, 1, 12.50, 25}, long: tokenRates{20, 75, 2, 25, 50}},
	"gpt-rosalind-research":    {short: tokenRates{input: 5, output: 25, cached: .50}, shortOnly: true},
	"gpt-rosalind-discovery":   {short: tokenRates{input: 5, output: 25, cached: .50}, shortOnly: true},
	"gpt-6.2-astra-law":        {short: tokenRates{8, 40, .40, 10, 20}, long: tokenRates{16, 60, .80, 20, 40}},
	"gpt-6-astra-law":          {short: tokenRates{input: 10, output: 50, cached: 1}, long: tokenRates{input: 20, output: 75, cached: 2}},
	"gpt-6.3-astra-healthcare": {short: tokenRates{8, 40, .40, 10, 20}, long: tokenRates{16, 60, .80, 20, 40}},
	"gpt-6.2-astra-healthcare": {short: tokenRates{8, 40, .40, 10, 20}, long: tokenRates{16, 60, .80, 20, 40}},
	"gpt-6.2-sol-healthcare":   {short: tokenRates{2, 10, .10, 2.50, 5}, long: tokenRates{4, 15, .20, 5, 10}},
	"gpt-6-astra-healthcare":   {short: tokenRates{input: 10, output: 50, cached: 1}, long: tokenRates{input: 20, output: 75, cached: 2}},
	"gpt-6.1-sol-healthcare":   {short: tokenRates{input: 2, output: 10, cached: .10}, long: tokenRates{input: 4, output: 15, cached: .20}},
	"gpt-6.1-terra-healthcare": {short: tokenRates{1, 5, .05, 1.25, 2.50}, long: tokenRates{2, 7.50, .10, 2.50, 5}},
	"gpt-6-luna-healthcare":    {short: tokenRates{.10, .50, .01, .125, .25}, long: tokenRates{.20, .75, .02, .25, .50}},
	"chat-latest":              {short: tokenRates{input: 5, output: 30, cached: .50}},
	"gpt-5.3-codex":            {short: tokenRates{input: 1.75, output: 14, cached: .175}},
}

type realtimeRates struct {
	text, audio, image tokenRates
}

var standardRealtime = map[string]realtimeRates{
	"gpt-realtime-2.1":      {text: tokenRates{input: 4, output: 24, cached: .40}, audio: tokenRates{input: 32, output: 64, cached: .40}, image: tokenRates{input: 5, cached: .50}},
	"gpt-realtime-2.1-mini": {text: tokenRates{input: .60, output: 2.40, cached: .06}, audio: tokenRates{input: 10, output: 20, cached: .30}, image: tokenRates{input: .80, cached: .08}},
	"gpt-realtime-2":        {text: tokenRates{input: 4, output: 24, cached: .40}, audio: tokenRates{input: 32, output: 64, cached: .40}, image: tokenRates{input: 5, cached: .50}},
	"gpt-realtime-1.5":      {text: tokenRates{input: 4, output: 16, cached: .40}, audio: tokenRates{input: 32, output: 64, cached: .40}, image: tokenRates{input: 5, cached: .50}},
	"gpt-realtime":          {text: tokenRates{input: 4, output: 16, cached: .40}, audio: tokenRates{input: 32, output: 64, cached: .40}, image: tokenRates{input: 5, cached: .50}},
	"gpt-realtime-mini":     {text: tokenRates{input: .60, output: 2.40, cached: .06}, audio: tokenRates{input: 10, output: 20, cached: .30}, image: tokenRates{input: .80, cached: .08}},
}

// 公式の個別モデルページ (https://developers.openai.com/api/docs/models/all) で確認した
// スナップショットだけを対応付ける。停止済みIDや名前が似た自前モデルには単価を流用しない。
var standardSnapshots = map[string]string{
	"gpt-5.5-2026-04-23":           "gpt-5.5",
	"gpt-5.5-pro-2026-04-23":       "gpt-5.5-pro",
	"gpt-5.4-2026-03-05":           "gpt-5.4",
	"gpt-5.4-pro-2026-03-05":       "gpt-5.4-pro",
	"gpt-5.4-mini-2026-03-17":      "gpt-5.4-mini",
	"gpt-5.4-nano-2026-03-17":      "gpt-5.4-nano",
	"gpt-5.2-2025-12-11":           "gpt-5.2",
	"gpt-5.2-pro-2025-12-11":       "gpt-5.2-pro",
	"gpt-5.1-2025-11-13":           "gpt-5.1",
	"gpt-4.1-2025-04-14":           "gpt-4.1",
	"gpt-4.1-mini-2025-04-14":      "gpt-4.1-mini",
	"gpt-4o-2024-08-06":            "gpt-4o",
	"gpt-4o-2024-11-20":            "gpt-4o",
	"gpt-4o-mini-2024-07-18":       "gpt-4o-mini",
	"gpt-realtime-2025-08-28":      "gpt-realtime",
	"gpt-realtime-mini-2025-12-15": "gpt-realtime-mini",
}
