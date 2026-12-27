// Package aiusage は、会話の動作から独立してAIの利用量を計測する。
package aiusage

import (
	"net/url"
	"time"
)

const (
	Realtime         = "realtime"
	Transcription    = "transcription"
	Decision         = "decision"
	PhraseGeneration = "phrase_generation"
	Brain            = "brain"
	Memory           = "memory"
	Ordinary         = "ordinary"
	Tool             = "tool"
	Mixed            = "mixed"
)

type Tokens struct {
	Text  *int64 `json:"text_tokens,omitempty"`
	Audio *int64 `json:"audio_tokens,omitempty"`
	Image *int64 `json:"image_tokens,omitempty"`
}

type InputDetails struct {
	Tokens
	Cached        *int64  `json:"cached_tokens,omitempty"`
	CacheWrites   *int64  `json:"cache_write_tokens,omitempty"`
	CachedDetails *Tokens `json:"cached_tokens_details,omitempty"`
	WriteDetails  *struct {
		Short *int64 `json:"ttl_30m_tokens,omitempty"`
		Long  *int64 `json:"ttl_12h_tokens,omitempty"`
	} `json:"cache_write_tokens_details,omitempty"`
}

// Usage はAPIが返さなかった値と実際の0を区別する。
type Usage struct {
	DurationSeconds *float64      `json:"duration_seconds,omitempty"`
	Input           *int64        `json:"input_tokens,omitempty"`
	Output          *int64        `json:"output_tokens,omitempty"`
	RealtimeInput   *InputDetails `json:"input_token_details,omitempty"`
	ResponsesInput  *InputDetails `json:"input_tokens_details,omitempty"`
	RealtimeOutput  *Tokens       `json:"output_token_details,omitempty"`
	ResponsesOutput *struct {
		Reasoning *int64 `json:"reasoning_tokens,omitempty"`
	} `json:"output_tokens_details,omitempty"`
}

func (u *Usage) Cached() *int64 {
	if u == nil {
		return nil
	}
	if u.RealtimeInput != nil {
		return u.RealtimeInput.Cached
	}
	if u.ResponsesInput != nil {
		return u.ResponsesInput.Cached
	}
	return nil
}

type Call struct {
	ID              string    `json:"id"`
	Origin          string    `json:"-"`
	Group           string    `json:"-"`
	ProviderID      string    `json:"provider_id,omitempty"`
	AI              string    `json:"ai"`
	Model           string    `json:"model"`
	ReasoningEffort string    `json:"reasoning_effort,omitempty"`
	Purpose         string    `json:"purpose"`
	Class           string    `json:"class"`
	Status          string    `json:"status"`
	Started         time.Time `json:"started_at"`
	ElapsedMS       *int64    `json:"elapsed_ms,omitempty"`
	Usage           *Usage    `json:"usage,omitempty"`
	Cost            *float64  `json:"cost_usd,omitempty"`
	RateVersion     string    `json:"rate_version,omitempty"`
	Standard        bool      `json:"-"`
	WebSearch       bool      `json:"web_search,omitempty"`
}

// StandardEndpoint は公式APIの標準単価を適用できる送信先か判定する。URL自体は計測へ渡さない。
func StandardEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	return err == nil && (u.Scheme == "https" || u.Scheme == "wss") && u.Hostname() == "api.openai.com"
}

// Estimate は公式の標準単価によるモデル利用分のみを見積もる。後から単価表が変わっても保存済みの額は再計算しない。
// https://developers.openai.com/api/docs/pricing
// https://developers.openai.com/api/docs/guides/prompt-caching
func Estimate(c *Call) {
	u := c.Usage
	if c.Standard && u != nil && c.AI == Transcription && c.Model == "gpt-transcribe" && u.DurationSeconds != nil && *u.DurationSeconds >= 0 {
		cost := *u.DurationSeconds * .0045 / 60
		c.Cost, c.RateVersion = &cost, rateVersion
		return
	}
	if !c.Standard || u == nil || !valid(u.Input) || !valid(u.Output) {
		return
	}
	model := c.Model
	if alias, ok := standardSnapshots[model]; ok {
		model = alias
	}
	var cost float64
	var ok bool
	switch c.AI {
	case Realtime:
		cost, ok = estimateRealtime(model, u)
	case Decision:
		// Decisions は Luna と同じ入力・キャッシュ単価。出力のみ無料。
		if model == "gpt-6-luna" {
			copy := *u
			zero := int64(0)
			copy.Output = &zero
			cost, ok = estimateResponses(model, &copy)
		}
	case Brain, Memory, PhraseGeneration:
		cost, ok = estimateResponses(model, u)
	}
	if ok {
		cost /= 1_000_000
		c.Cost, c.RateVersion = &cost, rateVersion
	}
}

func estimateResponses(model string, u *Usage) (float64, bool) {
	price, ok := standardResponses[model]
	d := u.ResponsesInput
	if !ok || d == nil || !valid(d.Cached) || *d.Cached > *u.Input || d.Audio != nil && *d.Audio != 0 {
		return 0, false
	}
	rate := price.short
	if *u.Input > longContextThreshold {
		if price.shortOnly {
			return 0, false
		}
		if price.long.input > 0 {
			rate = price.long
		}
	}
	cached := *d.Cached
	if cached > 0 && rate.cached == 0 {
		return 0, false
	}

	var writes, short, long int64
	if d.CacheWrites == nil {
		// 書き込み課金があるモデルで、APIが返さない書き込み数を0とみなさない。
		if rate.write30m > 0 || rate.write12h > 0 {
			return 0, false
		}
	} else {
		writes = *d.CacheWrites
		if writes < 0 || writes > *u.Input-cached {
			return 0, false
		}
	}
	if writes > 0 {
		v := d.WriteDetails
		if v == nil || !valid(v.Short) || !valid(v.Long) || *v.Short > writes || *v.Long != writes-*v.Short {
			return 0, false
		}
		short, long = *v.Short, *v.Long
		if short > 0 && rate.write30m == 0 || long > 0 && rate.write12h == 0 {
			return 0, false
		}
	}
	normal := *u.Input - cached - writes
	return float64(normal)*rate.input + float64(cached)*rate.cached +
		float64(short)*rate.write30m + float64(long)*rate.write12h + float64(*u.Output)*rate.output, true
}

func estimateRealtime(model string, u *Usage) (float64, bool) {
	price, ok := standardRealtime[model]
	d := u.RealtimeInput
	if !ok || d == nil || !valid(d.Cached) || *d.Cached > *u.Input {
		return 0, false
	}
	in, ok := modalities(d.Tokens, *u.Input)
	if !ok {
		return 0, false
	}
	var cached [3]int64
	if *d.Cached > 0 {
		if d.CachedDetails == nil {
			return 0, false
		}
		cached, ok = modalities(*d.CachedDetails, *d.Cached)
		if !ok {
			return 0, false
		}
	}
	var cost float64
	rates := [...]tokenRates{price.text, price.audio, price.image}
	for i, n := range in {
		if cached[i] > n {
			return 0, false
		}
		cost += float64(n-cached[i])*rates[i].input + float64(cached[i])*rates[i].cached
	}
	if *u.Output > 0 {
		if u.RealtimeOutput == nil {
			return 0, false
		}
		output, ok := modalities(*u.RealtimeOutput, *u.Output)
		if !ok || output[2] != 0 {
			return 0, false
		}
		cost += float64(output[0])*price.text.output + float64(output[1])*price.audio.output
	}
	return cost, true
}

func valid(v *int64) bool { return v != nil && *v >= 0 }

func modalities(v Tokens, total int64) ([3]int64, bool) {
	var out [3]int64
	for i, p := range []*int64{v.Text, v.Audio, v.Image} {
		if p != nil {
			if *p < 0 || *p > total {
				return [3]int64{}, false
			}
			out[i] = *p
			total -= *p
		}
	}
	return out, total == 0
}

func isVoiceAI(ai string) bool { return ai == Realtime || ai == Transcription || ai == Decision }
