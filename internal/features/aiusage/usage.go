// Package aiusage は、会話の動作から独立してAIの利用量を計測する。
package aiusage

import (
	"net/url"
	"time"
)

const (
	Realtime    = "realtime"
	Brain       = "brain"
	Memory      = "memory"
	Ordinary    = "ordinary"
	Tool        = "tool"
	Mixed       = "mixed"
	rateVersion = "openai-standard-2026-12-20"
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
	ID          string    `json:"id"`
	Origin      string    `json:"-"`
	Group       string    `json:"-"`
	ProviderID  string    `json:"provider_id,omitempty"`
	AI          string    `json:"ai"`
	Model       string    `json:"model"`
	Purpose     string    `json:"purpose"`
	Class       string    `json:"class"`
	Status      string    `json:"status"`
	Started     time.Time `json:"started_at"`
	ElapsedMS   *int64    `json:"elapsed_ms,omitempty"`
	Usage       *Usage    `json:"usage,omitempty"`
	Cost        *float64  `json:"cost_usd,omitempty"`
	RateVersion string    `json:"rate_version,omitempty"`
	Standard    bool      `json:"-"`
	WebSearch   bool      `json:"web_search,omitempty"`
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
	if !c.Standard || u == nil || !valid(u.Input) || !valid(u.Output) {
		return
	}
	var cost float64
	switch c.Model {
	case "gpt-6.1-terra", "gpt-5.6-luna":
		if c.AI == Realtime || u.ResponsesInput == nil {
			return
		}
		d := u.ResponsesInput
		if !valid(d.Cached) || !valid(d.CacheWrites) {
			return
		}
		normal := *u.Input - *d.Cached - *d.CacheWrites
		if normal < 0 {
			return
		}
		var short, long int64
		if *d.CacheWrites > 0 {
			if d.WriteDetails == nil || !valid(d.WriteDetails.Short) || !valid(d.WriteDetails.Long) {
				return
			}
			short, long = *d.WriteDetails.Short, *d.WriteDetails.Long
			if short+long != *d.CacheWrites {
				return
			}
		}
		in, out, read := 1.0, 5.0, 0.05
		if c.Model == "gpt-5.6-luna" {
			// 長い入力での単価が確認できるTerraと区別する。
			if *u.Input > 272000 {
				return
			}
			in, out, read = .20, 1.20, .02
		} else if *u.Input > 272000 {
			in, out, read = in*2, out*1.5, read*2
		}
		cost = float64(normal)*in + float64(*d.Cached)*read + float64(short)*1.25*in + float64(long)*2.5*in + float64(*u.Output)*out
	case "gpt-realtime-2.1":
		if c.AI != Realtime || u.RealtimeInput == nil || !valid(u.RealtimeInput.Cached) {
			return
		}
		d := u.RealtimeInput
		if *d.Cached > *u.Input {
			return
		}
		in, ok := modalities(d.Tokens, *u.Input)
		if !ok {
			return
		}
		var cached [3]int64
		if *d.Cached > 0 {
			if d.CachedDetails == nil {
				return
			}
			cached, ok = modalities(*d.CachedDetails, *d.Cached)
			if !ok {
				return
			}
		}
		rates, reads := [3]float64{4, 32, 5}, [3]float64{.40, .40, .50}
		for i, n := range in {
			if cached[i] > n {
				return
			}
			cost += float64(n-cached[i])*rates[i] + float64(cached[i])*reads[i]
		}
		if *u.Output > 0 {
			if u.RealtimeOutput == nil {
				return
			}
			output, ok := modalities(*u.RealtimeOutput, *u.Output)
			if !ok || output[2] != 0 {
				return
			}
			cost += float64(output[0])*24 + float64(output[1])*64
		}
	default:
		return
	}
	cost /= 1_000_000
	c.Cost, c.RateVersion = &cost, rateVersion
}

func valid(v *int64) bool { return v != nil && *v >= 0 }

func modalities(v Tokens, total int64) ([3]int64, bool) {
	var out [3]int64
	for i, p := range []*int64{v.Text, v.Audio, v.Image} {
		if p != nil {
			if *p < 0 {
				return out, false
			}
			out[i] = *p
		}
	}
	return out, out[0]+out[1]+out[2] == total
}
