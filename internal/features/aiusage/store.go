package aiusage

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

// event は指標だけを持つ。会話の本文や秘密情報を渡せるフィールドは設けない。
type event struct {
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"`
	ID       string    `json:"id,omitempty"`
	Origin   string    `json:"origin,omitempty"`
	Source   string    `json:"source,omitempty"`
	Images   int       `json:"images,omitempty"`
	Text     bool      `json:"has_text,omitempty"`
	Followup bool      `json:"followup,omitempty"`
	fallback string
	Call     *Call `json:"call,omitempty"`
}

type Store struct {
	queue   chan event
	mu      sync.RWMutex
	dropped atomic.Uint64
	failed  atomic.Bool
	limited atomic.Bool
	groups  map[string]*group
	anchors map[string]string
	seen    map[string]bool
	active  string
	calls   map[string]*event
	inputs  []event
	outputs []event
	phases  []event
}

type group struct {
	ID     string     `json:"id"`
	Start  time.Time  `json:"start"`
	End    *time.Time `json:"end,omitempty"`
	Source string     `json:"source"`
	Voice  int
}

// Open は既存の記録を復元し、ファイルの書き込みを会話のゴルーチンから分ける。
// 計測が使えない場合にも、呼び出し元は会話を開始できる。
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	s := newStore()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 4096), 128*1024)
	for scan.Scan() {
		var e event
		if json.Unmarshal(scan.Bytes(), &e) != nil {
			s.limited.Store(true)
			continue
		}
		s.apply(e)
	}
	if err := scan.Err(); err != nil {
		f.Close()
		return nil, err
	}
	// 再起動前に開いていた行に、新しい入力を混ぜない。
	if s.active != "" {
		e := event{Kind: "close", At: time.Now().UTC()}
		if err := json.NewEncoder(f).Encode(e); err != nil {
			s.failed.Store(true)
		}
		s.apply(e)
	}
	go s.run(ctx, f)
	return s, nil
}

func newStore() *Store {
	return &Store{queue: make(chan event, 512), groups: make(map[string]*group), anchors: make(map[string]string), seen: make(map[string]bool), calls: make(map[string]*event)}
}

func (s *Store) run(ctx context.Context, f *os.File) {
	defer f.Close()
	appendEvent := func(e event) {
		// JSONを1行ずつ保存する。ファイルが書けなくなったときは、欠落を画面に出す。
		if !s.failed.Load() {
			if err := json.NewEncoder(f).Encode(e); err != nil {
				s.failed.Store(true)
				log.Print("aiusage: 計測データを保存できません")
			}
		}
		s.mu.Lock()
		s.apply(e)
		s.mu.Unlock()
	}
	for {
		select {
		case e := <-s.queue:
			appendEvent(e)
		case <-ctx.Done():
			// すでに受け取った分だけ書く。終了中の会話処理を待たせない。
			for n := len(s.queue); n > 0; n-- {
				appendEvent(<-s.queue)
			}
			return
		}
	}
}

func (s *Store) record(e event) {
	if s == nil {
		return
	}
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	select {
	case s.queue <- e:
	default:
		s.dropped.Add(1)
	}
}

func (s *Store) Activate(source, id string) {
	if s == nil {
		return
	}
	if source == "" {
		source = "unattributed"
	}
	s.record(event{Kind: "active", ID: uuid.NewString(), Origin: id, Source: source})
}

// After と Run で、最後の会話の合図から30分後に集計の行だけを閉じる。
func (*Store) After() time.Duration  { return 30 * time.Minute }
func (s *Store) Run(context.Context) { s.record(event{Kind: "close"}) }

func (s *Store) Input(id string, text bool, images int, at time.Time) {
	if id != "" {
		s.record(event{Kind: "input", ID: id, Text: text, Images: images, At: at})
	}
}

func (s *Store) Alias(id, origin string) {
	if id != "" && origin != "" {
		s.record(event{Kind: "alias", ID: id, Origin: origin})
	}
}

func (s *Store) Silence(phase, replyID string) {
	if replyID != "" {
		s.record(event{Kind: "silence", ID: replyID, Origin: replyID, Source: phase})
	}
}

func (s *Store) Output(id, origin string, followup bool) {
	if id != "" {
		s.record(event{Kind: "output", ID: id, Origin: origin, Followup: followup})
	}
}

func (s *Store) Start(c Call) {
	if c.ID != "" {
		s.record(event{Kind: "start_call", At: c.Started, ID: c.ID, Origin: c.Origin, Source: c.Group, Call: &c})
	}
}

func (s *Store) Finish(c Call) {
	if s == nil || c.ID == "" {
		return
	}
	Estimate(&c)
	s.record(event{Kind: "finish_call", ID: c.ID, Call: &c})
}

func (s *Store) apply(e event) {
	switch e.Kind {
	case "active":
		if e.Origin != "" && s.anchors[e.Origin] != "" {
			// 同じ要因を二重に数えず、遅着で会話を付け替えない。
			return
		}
		if s.active == "" {
			s.active = e.ID
			s.groups[e.ID] = &group{ID: e.ID, Start: e.At, Source: e.Source}
		}
		if e.Origin != "" && s.anchors[e.Origin] == "" {
			s.anchors[e.Origin] = s.active
		}
		if e.Source == "voice" {
			s.groups[s.active].Voice++
		}
	case "close":
		if s.active != "" {
			s.groups[s.active].End = &e.At
			s.active = ""
		}
	case "alias":
		if e.ID != e.Origin && !s.seen[e.Kind+"/"+e.ID] {
			s.seen[e.Kind+"/"+e.ID] = true
			s.anchors[e.ID] = e.Origin
		}
	case "silence":
		k := e.Kind + "/" + e.Source + "/" + e.ID
		if !s.seen[k] {
			s.seen[k] = true
			s.phases = append(s.phases, e)
		}
	case "input", "output":
		k := e.Kind + "/" + e.ID
		if s.seen[k] {
			return
		}
		s.seen[k] = true
		if e.Kind == "input" {
			// 先に受付に紐づく合図を待ち、それがなければ着信時に開いていた会話だけを使う。
			e.Origin = s.active
			s.inputs = append(s.inputs, e)
		} else {
			s.outputs = append(s.outputs, e)
		}
	case "start_call":
		if s.calls[e.ID] == nil && e.Call != nil {
			e.Call.Started = e.At
			if isVoiceAI(e.Call.AI) {
				e.fallback = s.active
			}
			s.calls[e.ID] = &e
		}
	case "finish_call":
		if c := s.calls[e.ID]; c != nil && c.Call.Status == "pending" {
			v := e.Call
			if v == nil {
				return
			}
			if v.Model == "" {
				v.Model = c.Call.Model
			}
			if v.ReasoningEffort == "" {
				v.ReasoningEffort = c.Call.ReasoningEffort
			}
			v.AI, v.Purpose, v.Started = c.Call.AI, c.Call.Purpose, c.Call.Started
			ms := e.At.Sub(c.At).Milliseconds()
			if ms >= 0 && v.AI != Transcription {
				v.ElapsedMS = &ms
			}
			c.Call = v
		}
	}
}

func (s *Store) resolve(id string, fallback map[string]string) string {
	for n := 0; id != "" && n <= len(s.anchors); n++ {
		if s.groups[id] != nil {
			return id
		}
		if next := s.anchors[id]; next != "" {
			id = next
		} else {
			id = fallback[id]
		}
	}
	return ""
}

var errUnavailable = errors.New("計測を開始できませんでした")
