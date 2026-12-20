package aiusage

import (
	"encoding/json"
	"net/http"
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

type Flow struct {
	Input  Number `json:"input"`
	Output Number `json:"output"`
}

type Summary struct {
	Calls       int              `json:"calls"`
	Input       Number           `json:"input"`
	Cache       Number           `json:"cache"`
	Output      Number           `json:"output"`
	Cost        float64          `json:"cost"`
	UnknownCost int              `json:"unknown_cost"`
	ByClass     map[string]*Flow `json:"by_class"`
}

func (s *Summary) add(c *Call) {
	s.Calls++
	if c.Cost == nil {
		s.UnknownCost++
	} else {
		s.Cost += *c.Cost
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
	Sources      map[string]int      `json:"sources,omitempty"`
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
	Rows     []*Row              `json:"rows"`
	Day      map[string]*Summary `json:"days"`
	Dropped  uint64              `json:"dropped"`
	Degraded bool                `json:"degraded"`
}

func (s *Store) snapshot(from, to time.Time, dayLocation *time.Location, id string) Report {
	s.mu.RLock()
	defer s.mu.RUnlock()
	report := Report{Rows: []*Row{}, Day: map[string]*Summary{}, Dropped: s.dropped.Load(), Degraded: s.failed.Load() || s.limited.Load()}
	inRange := func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	rows := map[string]*Row{}
	for k, g := range s.groups {
		if id != "" && id != k || !inRange(g.Start) {
			continue
		}
		sources := make(map[string]int, len(g.Sources))
		for a, n := range g.Sources {
			sources[a] = n
		}
		rows[k] = &Row{ID: k, Start: g.Start, End: g.End, Source: g.Source, Sources: sources, AI: map[string]*Summary{}, Voice: sources["voice"]}
	}
	// 集計対象の会話とは別に、帰属が不明な処理も実行日ごとに表示する。
	other := func(source string, t time.Time) *Row {
		if !inRange(t) {
			return nil
		}
		key := source + "/" + t.In(dayLocation).Format("2006-01-02")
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
		if e.Call.AI == Realtime && e.Origin != "" {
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
		if inRange(e.At) {
			day := e.At.In(dayLocation).Format("2006-01-02")
			if report.Day[day] == nil {
				report.Day[day] = &Summary{}
			}
			report.Day[day].add(c)
		}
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
		q := r.URL.Query()
		to := time.Now().AddDate(0, 0, 1)
		from := to.AddDate(0, 0, -8)
		var err error
		if val := q.Get("from"); val != "" {
			from, err = time.Parse(time.RFC3339, val)
		}
		if err == nil {
			if val := q.Get("to"); val != "" {
				to, err = time.Parse(time.RFC3339, val)
			}
		}
		dayLocation := time.Local
		if tz := q.Get("time_zone"); tz != "" && err == nil {
			dayLocation, err = time.LoadLocation(tz)
		}
		if err != nil || !from.Before(to) || to.Sub(from) > 32*24*time.Hour {
			http.Error(w, "32日以内の有効な期間を指定してください", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(s.snapshot(from, to, dayLocation, q.Get("id")))
	})
}
