package aiusage

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func n(v int64) *int64 { return &v }
func rawUsage(t *testing.T, input string) *Usage {
	t.Helper()
	u := new(Usage)
	if err := json.Unmarshal([]byte(input), u); err != nil {
		t.Fatal(err)
	}
	return u
}

func TestEstimateRealtimeSeparatesCachedModalities(t *testing.T) {
	u := rawUsage(t, `{"input_tokens":1000,"output_tokens":10,"input_token_details":{"text_tokens":400,"audio_tokens":590,"image_tokens":10,"cached_tokens":510,"cached_tokens_details":{"text_tokens":300,"audio_tokens":200,"image_tokens":10}},"output_token_details":{"text_tokens":10}}`)
	c := Call{AI: Realtime, Model: "gpt-realtime-2.1", Standard: true, Usage: u}
	Estimate(&c)
	want := (100*4 + 390*32 + 500*.40 + 10*.50 + 10*24) / 1_000_000.
	if c.Cost == nil || math.Abs(*c.Cost-want) > 0.000000001 {
		t.Fatal(c.Cost)
	}
	u.RealtimeInput.CachedDetails = nil
	c.Cost = nil
	Estimate(&c)
	if c.Cost != nil {
		t.Fatal("種類の分からないキャッシュを推定した")
	}
}

func TestEstimateResponsesCountsReadsAndTwoWriteLifetimesOnce(t *testing.T) {
	u := rawUsage(t, `{"input_tokens":12000,"output_tokens":200,"input_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000,"cache_write_tokens_details":{"ttl_30m_tokens":3000,"ttl_12h_tokens":4000}},"output_tokens_details":{"reasoning_tokens":100}}`)
	c := Call{AI: Brain, Model: "gpt-6.1-terra", Standard: true, Usage: u}
	Estimate(&c)
	want := (1000 + 4000*.05 + 3000*1.25 + 4000*2.5 + 200*5) / 1_000_000.
	if c.Cost == nil || math.Abs(*c.Cost-want) > 0.000000001 {
		t.Fatal(c.Cost)
	}
	u.Input = n(280000)
	c.Cost = nil
	Estimate(&c)
	want = (269000*2 + 4000*.10 + 3000*2.50 + 4000*5 + 200*7.5) / 1_000_000.
	if c.Cost == nil || math.Abs(*c.Cost-want) > 0.000000001 {
		t.Fatal(c.Cost)
	}
	u.ResponsesInput.WriteDetails = nil
	c.Cost = nil
	Estimate(&c)
	if c.Cost != nil {
		t.Fatal("書き込み期間が欠けている")
	}
}

func TestConversationGroupingAndKnownUsage(t *testing.T) {
	s := newStore()
	start := time.Date(2026, 12, 20, 14, 58, 0, 0, time.UTC)
	add := func(min int, e event) { e.At = start.Add(time.Duration(min) * time.Minute); s.apply(e) }
	add(0, event{Kind: "active", ID: "g1", Source: "tap"})
	add(0, event{Kind: "start_call", ID: "r1", Origin: "voice-1", Call: &Call{ID: "r1", AI: Realtime, Status: "pending"}})
	add(1, event{Kind: "active", ID: "unused", Origin: "voice-1", Source: "voice"})
	add(1, event{Kind: "input", ID: "post-1", Text: true, Images: 2})
	add(2, event{Kind: "input", ID: "post-1", Text: true, Images: 2})
	add(2, event{Kind: "input", ID: "post-2", Images: 1})
	add(2, event{Kind: "alias", ID: "text-reply", Origin: "post-1"})
	add(2, event{Kind: "alias", ID: "reply", Origin: "voice-1"})
	add(7, event{Kind: "close"})
	add(7, event{Kind: "active", ID: "g2", Origin: "reminder-1", Source: "reminder"})
	add(9, event{Kind: "finish_call", ID: "r1", Call: &Call{Class: Ordinary, Status: "completed", Usage: &Usage{Input: n(50), Output: n(10)}}})
	add(9, event{Kind: "finish_call", ID: "r1", Call: &Call{Class: Ordinary, Status: "completed", Usage: &Usage{Input: n(900), Output: n(900)}}})
	add(9, event{Kind: "silence", ID: "reply", Origin: "reply", Source: "opt_in"})
	add(9, event{Kind: "silence", ID: "text-reply", Origin: "text-reply", Source: "playback"})
	add(9, event{Kind: "silence", ID: "text-reply", Origin: "text-reply", Source: "playback"})
	add(9, event{Kind: "start_call", ID: "brain1", Origin: "text-reply", Call: &Call{ID: "brain1", AI: Brain, Status: "pending"}})
	add(10, event{Kind: "finish_call", ID: "brain1", Call: &Call{Class: Tool, Status: "completed", Usage: &Usage{Input: n(60), Output: n(11)}}})
	add(10, event{Kind: "start_call", ID: "brain2", Origin: "voice-1", Call: &Call{ID: "brain2", AI: Brain, Status: "pending"}})
	add(10, event{Kind: "finish_call", ID: "brain2", Call: &Call{Class: Mixed, Status: "tool_call", Usage: &Usage{Input: n(70), Output: n(8)}}})
	add(10, event{Kind: "start_call", ID: "brain3", Origin: "voice-1", Call: &Call{ID: "brain3", AI: Brain, Status: "pending"}})
	add(10, event{Kind: "output", ID: "speech", Origin: "text-reply", Followup: true})
	add(10, event{Kind: "output", ID: "speech", Origin: "text-reply", Followup: true})
	add(12, event{Kind: "close"})
	add(13, event{Kind: "input", ID: "outside", Images: 1})
	add(13, event{Kind: "start_call", ID: "m1", Source: "memory", Call: &Call{ID: "m1", AI: Memory, Status: "pending"}})
	window := s.snapshot("")
	if len(window.Rows) != 4 {
		t.Fatalf("%+v", window)
	}
	mux := http.NewServeMux()
	RegisterHTTP(mux, s)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, httptest.NewRequest("GET", "/api/ai-usage?id=g1", nil))
	var report Report
	if err := json.NewDecoder(response.Body).Decode(&report); err != nil || len(report.Rows) != 1 {
		t.Fatalf("HTTP %d %+v: %v", response.Code, report, err)
	}
	r := report.Rows[0]
	if r.Voice != 1 || r.Text != 1 || r.Images != 3 || r.Answers != 1 || r.Followups != 1 || len(r.Calls) != 4 || r.Source != "tap" || r.AI[Realtime].Input.Value != 50 || r.UnknownCost != 4 || r.Silence["opt_in"] != 1 || r.Silence["playback"] != 1 || r.FirstAudioMS == nil {
		t.Fatalf("%+v", r)
	}
	stats := r.AI[Brain]
	if stats.Calls != 3 || stats.Input.Value != 130 || stats.Input.Unknown != 1 || stats.ByClass[Tool].Input.Value != 60 || stats.ByClass[Mixed].Input.Value != 70 || stats.ByClass[Mixed].Input.Unknown != 1 {
		t.Fatalf("%+v", stats)
	}
}

func TestJournalReopensWithoutMovingOldAttribution(t *testing.T) {
	p := filepath.Join(t.TempDir(), "usage.jsonl")
	ctx, cancel := context.WithCancel(t.Context())
	s, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	s.Activate("voice", "input")
	s.Alias("reply", "input")
	s.Start(Call{ID: "one", Origin: "reply", AI: Brain, Status: "pending"})
	s.Finish(Call{ID: "one", Class: Ordinary, Status: "completed"})
	s.Run(ctx)
	cancel()
	deadline := time.Now().Add(time.Second)
	for {
		v, _ := os.ReadFile(p)
		if strings.Count(string(v), "\n") == 5 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("記録が書かれていません")
		}
		time.Sleep(time.Millisecond)
	}
	again, err := Open(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	r := again.snapshot("")
	if len(r.Rows) != 1 || r.Rows[0].End == nil || r.Rows[0].AI[Brain].Calls != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestSeparateVoiceUsageGroupsAndStartupCost(t *testing.T) {
	s := newStore()
	now := time.Now()
	s.apply(event{Kind: "active", ID: "conversation", Origin: "voice-id", Source: "voice", At: now})
	seconds := 10.0
	calls := []Call{
		{ID: "asr", AI: Transcription, Model: "gpt-transcribe", Standard: true, Usage: &Usage{DurationSeconds: &seconds}},
		{ID: "decision", AI: Decision, Model: "gpt-6-luna", Standard: true, Usage: &Usage{Input: n(1000), Output: n(0), ResponsesInput: &InputDetails{Cached: n(200), CacheWrites: n(0)}}},
		{ID: "old", AI: Realtime, Model: "gpt-realtime-2.1-mini", Usage: &Usage{Input: n(50), Output: n(10)}},
		{ID: "brain", AI: Brain, Model: "gpt-6.1-terra", Standard: true, Usage: &Usage{Input: n(1000), Output: n(100), ResponsesInput: &InputDetails{Cached: n(200), CacheWrites: n(0)}}},
		{ID: "startup", AI: PhraseGeneration, Model: "gpt-6-luna", Standard: true, Usage: &Usage{Input: n(1000), Output: n(100), ResponsesInput: &InputDetails{Cached: n(0), CacheWrites: n(0)}}},
	}
	var wantCost float64
	for _, v := range calls {
		source, origin := "", "voice-id"
		if v.AI == PhraseGeneration {
			source, origin = "outside", ""
		}
		started := v
		started.Status = "pending"
		s.apply(event{Kind: "start_call", ID: v.ID, Origin: origin, Source: source, At: now, Call: &started})
		v.Status = "completed"
		Estimate(&v)
		s.apply(event{Kind: "finish_call", ID: v.ID, At: now.Add(time.Second), Call: &v})
		if v.AI != PhraseGeneration && v.Cost != nil {
			wantCost += *v.Cost
		}
	}
	row := s.snapshot("conversation").Rows[0]
	if len(row.AI) != 4 || row.AI[Transcription].Duration.Seconds != 10 || row.AI[Transcription].Input.Unknown != 0 || row.AI[Decision].Cache.Value != 200 || row.AI[Realtime].Input.Value != 50 || row.AI[Brain].Output.Value != 100 || math.Abs(row.Cost-wantCost) > 1e-12 {
		t.Fatalf("conversation: %+v", row)
	}
	for _, r := range s.snapshot("").Rows {
		if r.Source == "outside" && r.AI[PhraseGeneration] != nil && r.UnknownCost == 0 {
			return
		}
	}
	t.Fatal("startup should not be attributed to the current conversation")
}

func TestUnansweredVoiceCallsKeepCurrentConversationAttribution(t *testing.T) {
	s := newStore()
	now := time.Now()
	s.apply(event{Kind: "active", ID: "current", Origin: "previous", Source: "voice", At: now})
	for _, name := range []string{Transcription, Decision} {
		call := Call{ID: name, AI: name, Status: "pending"}
		s.apply(event{Kind: "start_call", ID: name, Origin: "ignored-speech", At: now, Call: &call})
	}
	row := s.snapshot("current").Rows[0]
	if row.AI[Transcription] == nil || row.AI[Decision] == nil {
		t.Fatal(row.AI)
	}
}
