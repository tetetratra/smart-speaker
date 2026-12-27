package aiusage

import (
	"math"
	"reflect"
	"testing"
	"time"
)

func TestStandardResponsesCatalog(t *testing.T) {
	for _, tc := range []struct {
		name, model           string
		input, cached, output int64
		writes                *int64
		want                  float64
	}{
		{"current Luna", "gpt-6-luna", 12000, 2000, 380, n(0), (10000*.10 + 2000*.01 + 380*.50) / 1e6},
		{"dated default", "gpt-5.4-mini-2026-03-17", 12000, 2000, 180, nil, (10000*.75 + 2000*.075 + 180*4.50) / 1e6},
		{"flagship at boundary", "gpt-6.3-astra", 272000, 10000, 110, n(0), (262000*8 + 10000*.40 + 110*40) / 1e6},
		{"flagship above boundary", "gpt-6.3-astra", 272001, 10000, 110, n(0), (262001*16 + 10000*.80 + 110*60) / 1e6},
		{"legacy Luna long", "gpt-5.6-luna", 272001, 1000, 110, n(0), (271001*.40 + 1000*.04 + 110*1.80) / 1e6},
		{"legacy 4o snapshot", "gpt-4o-2024-11-20", 3000, 1000, 110, nil, (2000*2.50 + 1000*1.25 + 110*10) / 1e6},
		{"Codex", "gpt-5.3-codex", 3000, 1000, 110, nil, (2000*1.75 + 1000*.175 + 110*14) / 1e6},
		{"legal configuration", "gpt-6.2-astra-law", 3000, 1000, 110, n(0), (2000*8 + 1000*.40 + 110*40) / 1e6},
		{"explicit no cache discount", "gpt-5.5-pro", 3000, 1000, 100, nil, (3000*30 + 100*180) / 1e6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := Call{AI: Brain, Model: tc.model, Standard: true, Usage: &Usage{
				Input: n(tc.input), Output: n(tc.output), ResponsesInput: &InputDetails{Cached: n(tc.cached), CacheWrites: tc.writes},
			}}
			Estimate(&c)
			if c.Cost == nil || math.Abs(*c.Cost-tc.want) > 1e-10 || c.RateVersion != rateVersion || c.Model != tc.model {
				t.Fatalf("model=%s cost=%v expected=%v rate=%s", c.Model, c.Cost, tc.want, c.RateVersion)
			}
		})
	}
}

func TestKnownRealtimeModelsUseTheirOwnModalities(t *testing.T) {
	for _, tc := range []struct {
		model string
		want  float64
	}{
		{"gpt-realtime-2.1-mini", (90*.60 + 10*.06 + 180*10 + 20*.30 + 25*.80 + 5*.08 + 60*2.40 + 40*20) / 1e6},
		{"gpt-realtime-mini-2025-12-15", (90*.60 + 10*.06 + 180*10 + 20*.30 + 25*.80 + 5*.08 + 60*2.40 + 40*20) / 1e6},
		{"gpt-realtime-1.5", (90*4 + 10*.40 + 180*32 + 20*.40 + 25*5 + 5*.50 + 60*16 + 40*64) / 1e6},
		{"gpt-realtime-2", (90*4 + 10*.40 + 180*32 + 20*.40 + 25*5 + 5*.50 + 60*24 + 40*64) / 1e6},
	} {
		t.Run(tc.model, func(t *testing.T) {
			u := rawUsage(t, "{\"input_tokens\":330,\"output_tokens\":100,\"input_token_details\":{\"text_tokens\":100,\"audio_tokens\":200,\"image_tokens\":30,\"cached_tokens\":35,\"cached_tokens_details\":{\"text_tokens\":10,\"audio_tokens\":20,\"image_tokens\":5}},\"output_token_details\":{\"text_tokens\":60,\"audio_tokens\":40}}")
			c := Call{AI: Realtime, Model: tc.model, Standard: true, Usage: u}
			Estimate(&c)
			if c.Cost == nil || math.Abs(*c.Cost-tc.want) > 1e-10 || c.RateVersion != rateVersion {
				t.Fatalf("cost=%v expected=%v rate=%s", c.Cost, tc.want, c.RateVersion)
			}
		})
	}
}

func TestEstimateDoesNotGuessPrices(t *testing.T) {
	u := &Usage{Input: n(300000), Output: n(110), ResponsesInput: &InputDetails{Cached: n(2000)}}
	for _, tc := range []Call{
		{AI: Brain, Model: "gpt-6.3-astra", Standard: false, Usage: u},
		{AI: Brain, Model: "gpt-4o-unlisted-custom", Standard: true, Usage: u},
		{AI: Brain, Model: "gpt-4o-2024-05-13", Standard: true, Usage: u},
		{AI: Brain, Model: "gpt-6-rosalind-mock", Standard: true, Usage: u},
		{AI: Brain, Model: "gpt-rosalind-research", Standard: true, Usage: u},
		{AI: Brain, Model: "gpt-5.2-pro", Standard: true, Usage: u},
		{AI: Brain, Model: "gpt-6.3-astra", Standard: true, Usage: u}, // 書き込み数が不明
		{AI: Realtime, Model: "gpt-live-1.2", Standard: true, Usage: u},
		{AI: Brain, Model: "text-embedding-3-small", Standard: true, Usage: u},
		{AI: Brain, Model: "gpt-image-2.6-flare", Standard: true, Usage: u},
		{AI: Brain, Model: "whisper-1", Standard: true, Usage: u},
		{AI: Realtime, Model: "gpt-6.1-terra", Standard: true, Usage: u},
		{AI: Brain, Model: "gpt-4.1", Standard: true, Usage: &Usage{Input: n(100), Output: n(10), ResponsesInput: &InputDetails{Cached: n(0), CacheWrites: n(50)}}},
		{AI: Brain, Model: "gpt-6.3-astra", Standard: true, Usage: &Usage{Input: n(100), Output: n(10), ResponsesInput: &InputDetails{Tokens: Tokens{Audio: n(1)}, Cached: n(0), CacheWrites: n(0)}}},
		{AI: Brain, Model: "gpt-4.1", Standard: true, Usage: &Usage{Input: n(100), Output: n(10), ResponsesInput: &InputDetails{}}},
	} {
		Estimate(&tc)
		if tc.Cost != nil || tc.RateVersion != "" {
			t.Errorf("推定できない呼び出しに費用がついた: %+v", tc)
		}
	}
	for _, endpoint := range []string{"https://us.api.openai.com/v1/responses", "https://api.openai.com.example.invalid/v1/responses", "http://api.openai.com/v1/responses"} {
		if StandardEndpoint(endpoint) {
			t.Errorf("公式グローバルStandard以外に適用される: %s", endpoint)
		}
	}
}

func TestOverviewListsRecordedModelIDsWithoutRepricingHistory(t *testing.T) {
	s := newStore()
	now := time.Now()
	s.apply(event{Kind: "active", ID: "group", At: now})
	for _, info := range []struct{ id, fallback, actual string }{
		{"a", "gpt-6-luna", "gpt-6.3-astra"},
		{"b", "gpt-5.2", ""},
		{"c", "gpt-6.3-astra", ""},
		{"d", "", ""},
	} {
		s.apply(event{Kind: "start_call", ID: info.id, At: now, Call: &Call{
			ID: info.id, AI: Realtime, Model: info.fallback, Status: "pending",
		}})
		s.apply(event{Kind: "finish_call", ID: info.id, At: now, Call: &Call{
			ID: info.id, Model: info.actual, Status: "completed",
		}})
	}
	report := s.snapshot("")
	if len(report.Rows) != 1 {
		t.Fatal(report)
	}
	summary := report.Rows[0].AI[Realtime]
	if !reflect.DeepEqual(summary.Models, []string{"gpt-5.2", "gpt-6.3-astra"}) ||
		summary.Calls != 4 || summary.UnknownModel != 1 || summary.UnknownCost != 4 {
		t.Fatalf("モデルIDまたは保存時の推定状態が変わった: %+v", summary)
	}
}

func TestDecisionAndTranscriptionPrices(t *testing.T) {
	seconds := 60.0
	speech := Call{AI: Transcription, Model: "gpt-transcribe", Standard: true, Usage: &Usage{DurationSeconds: &seconds}}
	Estimate(&speech)
	if speech.Cost == nil || *speech.Cost != .0045 {
		t.Fatal(speech.Cost)
	}
	u := &Usage{Input: n(1000), Output: n(50), ResponsesInput: &InputDetails{Cached: n(200), CacheWrites: n(0)}}
	c := Call{AI: Decision, Model: "gpt-6-luna", Standard: true, Usage: u}
	Estimate(&c)
	if c.Cost == nil || math.Abs(*c.Cost-(800*.10+200*.01)/1e6) > 1e-12 {
		t.Fatal(c.Cost)
	}
	u.ResponsesInput.CacheWrites = n(100)
	u.ResponsesInput.WriteDetails = &struct {
		Short *int64 `json:"ttl_30m_tokens,omitempty"`
		Long  *int64 `json:"ttl_12h_tokens,omitempty"`
	}{n(60), n(40)}
	Estimate(&c)
	if c.Cost == nil || math.Abs(*c.Cost-(700*.10+200*.01+60*.125+40*.25)/1e6) > 1e-12 {
		t.Fatal(c.Cost)
	}
}

func TestOverviewGroupsDistinctRecordedReasoningEffortsByModel(t *testing.T) {
	s := newStore()
	now := time.Now()
	s.apply(event{Kind: "active", ID: "group", At: now})
	calls := []Call{
		{ID: "a", AI: Brain, Model: "luna", ReasoningEffort: "low"},
		{ID: "b", AI: Brain, Model: "luna", ReasoningEffort: "medium"},
		{ID: "c", AI: Brain, Model: "luna", ReasoningEffort: "low"},
		{ID: "d", AI: Brain, Model: "terra", ReasoningEffort: "low"},
		{ID: "old", AI: Brain, Model: "luna"}, // 旧記録の強度は不明のまま残す
		{ID: "speech", AI: Transcription, Model: "transcribe"},
	}
	for _, c := range calls {
		start := c
		start.Status = "pending"
		s.apply(event{Kind: "start_call", ID: c.ID, Origin: "group", At: now, Call: &start})
		// 完了時に省いても開始時の強度とモデルを引き継ぐ。
		s.apply(event{Kind: "finish_call", ID: c.ID, At: now, Call: &Call{ID: c.ID, Status: "completed"}})
	}
	report := s.snapshot("group")
	if len(report.Rows) != 1 {
		t.Fatal(report)
	}
	brain := report.Rows[0].AI[Brain]
	if brain == nil || !reflect.DeepEqual(brain.Models, []string{"luna", "terra"}) ||
		!reflect.DeepEqual(brain.ModelReasoningEfforts, map[string][]string{"luna": {"", "low", "medium"}, "terra": {"low"}}) ||
		brain.Calls != 5 {
		t.Fatal(brain)
	}
	if speech := report.Rows[0].AI[Transcription]; speech == nil || len(speech.ModelReasoningEfforts) != 0 {
		t.Fatal(speech)
	}
	got := map[string]string{}
	for _, call := range report.Rows[0].Calls {
		got[call.ID] = call.ReasoningEffort
	}
	if got["a"] != "low" || got["b"] != "medium" || got["old"] != "" || got["d"] != "low" {
		t.Fatal(got)
	}
}
