package aiusage

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"time"
)

type Number struct {
	Value   int64 `json:"value"`
	Unknown int   `json:"unknown"`
}

func (n *Number) add(value *int64) {
	if !valid(value) {
		n.Unknown++
		return
	}
	n.Value += *value
}

type DurationStat struct {
	Seconds float64 `json:"seconds"`
	Unknown int     `json:"unknown"`
}

type Flow struct {
	Input  Number `json:"input"`
	Output Number `json:"output"`
}

type Summary struct {
	Duration              *DurationStat       `json:"duration,omitempty"`
	Calls                 int                 `json:"calls"`
	Models                []string            `json:"models,omitempty"`
	ModelReasoningEfforts map[string][]string `json:"model_reasoning_efforts,omitempty"`
	UnknownModel          int                 `json:"unknown_model,omitempty"`
	Input                 Number              `json:"input"`
	Cache                 Number              `json:"cache"`
	Output                Number              `json:"output"`
	Cost                  float64             `json:"cost"`
	UnknownCost           int                 `json:"unknown_cost"`
	ByClass               map[string]*Flow    `json:"by_class"`
}

func (s *Summary) add(c *Call) {
	s.Calls++
	if c.Model == "" {
		s.UnknownModel++
	} else if i, found := slices.BinarySearch(s.Models, c.Model); !found {
		s.Models = slices.Insert(s.Models, i, c.Model)
	}
	// モデルIDの一覧はそのまま、各モデルに設定した推論強度を組み合わせて保持する。
	// 頭脳AIの過去の記録に強度がなければ空文字を残し、現在の設定からは推測しない。
	if c.Model != "" && (c.AI == Brain || c.ReasoningEffort != "") {
		if s.ModelReasoningEfforts == nil {
			s.ModelReasoningEfforts = map[string][]string{}
		}
		efforts := s.ModelReasoningEfforts[c.Model]
		if i, found := slices.BinarySearch(efforts, c.ReasoningEffort); !found {
			s.ModelReasoningEfforts[c.Model] = slices.Insert(efforts, i, c.ReasoningEffort)
		}
	}
	if c.Cost == nil {
		s.UnknownCost++
	} else {
		s.Cost += *c.Cost
	}
	if c.AI == Transcription {
		if s.Duration == nil {
			s.Duration = &DurationStat{}
		}
		if c.Usage != nil && c.Usage.DurationSeconds != nil && *c.Usage.DurationSeconds >= 0 {
			s.Duration.Seconds += *c.Usage.DurationSeconds
		} else {
			s.Duration.Unknown++
		}
		return
	}
	class := c.Class
	if class == "" {
		class = Mixed
	}
	if s.ByClass == nil {
		s.ByClass = map[string]*Flow{}
	}
	f := s.ByClass[class]
	if f == nil {
		f = &Flow{}
		s.ByClass[class] = f
	}
	var in, out *int64
	if c.Usage != nil {
		in, out = c.Usage.Input, c.Usage.Output
	}
	s.Input.add(in)
	s.Output.add(out)
	s.Cache.add(c.Usage.Cached())
	f.Input.add(in)
	f.Output.add(out)
}

type Row struct {
	ID           string              `json:"id"`
	Start        time.Time           `json:"start"`
	End          *time.Time          `json:"end,omitempty"`
	Source       string              `json:"source"`
	Voice        int                 `json:"voice"`
	Text         int                 `json:"text"`
	Images       int                 `json:"images"`
	Answers      int                 `json:"answers"`
	Followups    int                 `json:"followups"`
	Silence      map[string]int      `json:"silence,omitempty"`
	FirstAudioMS *int64              `json:"first_audio_ms,omitempty"`
	AI           map[string]*Summary `json:"ai"`
	Cost         float64             `json:"cost"`
	UnknownCost  int                 `json:"unknown_cost"`
	Calls        []*Call             `json:"calls,omitempty"`
}

type Report struct {
	Rows     []*Row `json:"rows"`
	Dropped  uint64 `json:"dropped"`
	Degraded bool   `json:"degraded"`
}

func (s *Store) snapshot(id string) Report {
	s.mu.RLock()
	defer s.mu.RUnlock()
	report := Report{Rows: []*Row{}, Dropped: s.dropped.Load(), Degraded: s.failed.Load() || s.limited.Load()}
	rows := map[string]*Row{}
	for k, g := range s.groups {
		if id != "" && id != k {
			continue
		}
		rows[k] = &Row{ID: k, Start: g.Start, End: g.End, Source: g.Source, AI: map[string]*Summary{}, Voice: g.Voice}
	}
	// 集計対象の会話とは別に、帰属が不明な処理も実行日ごとに表示する。
	other := func(source string, t time.Time) *Row {
		key := source + "/" + t.In(time.Local).Format("2006-01-02")
		if id != "" && id != key {
			return nil
		}
		if r := rows[key]; r != nil {
			if t.Before(r.Start) {
				r.Start = t
			}
			return r
		}
		r := &Row{ID: key, Start: t, Source: source, AI: map[string]*Summary{}}
		rows[key] = r
		return r
	}
	fallback := map[string]string{}
	originStart := map[string]time.Time{}
	for _, e := range s.inputs {
		if e.Text {
			originStart[e.ID] = e.At
		}
		group := s.resolve(e.ID, nil)
		if group == "" && e.Origin != "" {
			group = e.Origin
			fallback[e.ID] = group
		}
		r := rows[group]
		if group == "" {
			r = other("outside", e.At)
		}
		if r != nil {
			if e.Text {
				r.Text++
			}
			r.Images += e.Images
		}
	}
	for _, e := range s.calls {
		if isVoiceAI(e.Call.AI) && e.Origin != "" {
			if prior, exists := originStart[e.Origin]; !exists || e.At.Before(prior) {
				originStart[e.Origin] = e.At
			}
		}
	}
	for _, e := range s.phases {
		r := rows[s.resolve(e.Origin, fallback)]
		if r == nil {
			continue
		}
		if r.Silence == nil {
			r.Silence = map[string]int{}
		}
		r.Silence[e.Source]++
	}
	firstAudio := map[string]time.Time{}
	for _, e := range s.outputs {
		group := s.resolve(e.Origin, fallback)
		r := rows[group]
		if group == "" {
			r = other("unattributed", e.At)
		}
		if r != nil {
			r.Answers++
			if r.FirstAudioMS == nil || e.At.Before(firstAudio[r.ID]) {
				if start := s.findInput(e.Origin, originStart); !start.IsZero() && !e.At.Before(start) {
					ms := e.At.Sub(start).Milliseconds()
					r.FirstAudioMS = &ms
					firstAudio[r.ID] = e.At
				}
			}
			if e.Followup {
				r.Followups++
			}
		}
	}
	for _, e := range s.calls {
		group := s.resolve(e.Origin, fallback)
		if group == "" {
			group = e.fallback
		}
		r := rows[group]
		if group == "" {
			source := e.Source
			if source == "" {
				source = "unattributed"
			}
			r = other(source, e.At)
		}
		c := e.Call
		if r == nil {
			continue
		}
		if r.AI[c.AI] == nil {
			r.AI[c.AI] = &Summary{}
		}
		r.AI[c.AI].add(c)
		if c.Cost == nil {
			r.UnknownCost++
		} else {
			r.Cost += *c.Cost
		}
		if id != "" {
			r.Calls = append(r.Calls, c)
		}
	}
	for _, r := range rows {
		sort.Slice(r.Calls, func(i, j int) bool { return r.Calls[i].Started.Before(r.Calls[j].Started) })
		report.Rows = append(report.Rows, r)
	}
	sort.Slice(report.Rows, func(i, j int) bool { return report.Rows[i].Start.After(report.Rows[j].Start) })
	return report
}

func (s *Store) findInput(id string, times map[string]time.Time) time.Time {
	for n := 0; id != "" && n <= len(s.anchors); n++ {
		if at := times[id]; !at.IsZero() {
			return at
		}
		id = s.anchors[id]
	}
	return time.Time{}
}

func RegisterHTTP(mux *http.ServeMux, s *Store) {
	mux.HandleFunc("GET /api/ai-usage", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if s == nil {
			http.Error(w, errUnavailable.Error(), http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s.snapshot(r.URL.Query().Get("id")))
	})
}
