// Package schedules はスケジュールの機能をまとめる。スケジュールの保存と実行時刻の判定、会話中のツール、画面向けの HTTP API を持つ。アクションの実行は既存のスケジュール実行器が受け持つ。
package schedules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
)

type Spec struct {
	ActionID string  `json:"action_id"`
	Trigger  Trigger `json:"trigger"`
}
type Schedule struct {
	ID string `json:"id"`
	Spec
	NextRunAt  time.Time `json:"next_run_at,omitzero"`
	LastRunAt  time.Time `json:"last_run_at,omitzero"`
	LastStatus string    `json:"last_status"`
	LastError  string    `json:"last_error,omitempty"`
}
type Delivery struct {
	ID, ActionID string
	// Event は発火元の情報。時刻指定も含め、アクションのevent引数に渡す。
	Event json.RawMessage
	// Test は、通常のツール操作を行い、ツールの失敗もテスト結果へ返す。
	Test bool
}

// Event は購読記録・時刻による起動の共通のイベント情報。
type Event struct {
	Source    string         `json:"source"`
	Title     string         `json:"title"`
	Text      string         `json:"text"`
	Metadata  map[string]any `json:"metadata"`
	CreatedAt time.Time      `json:"created_at"`
}

func clockEvent(now time.Time) json.RawMessage {
	data, _ := json.Marshal(Event{Source: "schedule", Metadata: map[string]any{}, CreatedAt: now})
	return data
}

var ErrTestExecution = errors.New("スケジュールのテスト実行に失敗しました")

// Test は紐付くアクションを即時実行する。次回日時・実行状態は変更せず、一度きりのスケジュールも残す。
func (s *Service) Test(ctx context.Context, id string, event json.RawMessage) error {
	schedule, ok := s.store.get(id)
	if !ok {
		return os.ErrNotExist
	}
	if schedule.Trigger.Source != "" {
		var payload map[string]any
		if len(event) == 0 || json.Unmarshal(event, &payload) != nil || payload == nil {
			return fmt.Errorf("記録で動くスケジュールにはeventをJSONオブジェクトで指定してください")
		}
		if source, exists := payload["source"]; exists && source != schedule.Trigger.Source {
			return fmt.Errorf("event.sourceはスケジュールの記録の種類と一致させてください")
		}
		payload["source"] = schedule.Trigger.Source
		if schedule.Trigger.Title != "" {
			if title, exists := payload["title"]; exists && title != schedule.Trigger.Title {
				return fmt.Errorf("event.titleはスケジュールの見出しと一致させてください")
			}
			payload["title"] = schedule.Trigger.Title
		}
		if _, exists := payload["title"]; !exists {
			payload["title"] = ""
		}
		if _, exists := payload["text"]; !exists {
			payload["text"] = ""
		}
		if _, exists := payload["metadata"]; !exists {
			payload["metadata"] = map[string]any{}
		}
		if _, exists := payload["created_at"]; !exists {
			payload["created_at"] = time.Now().Format(time.RFC3339Nano)
		}
		event, _ = json.Marshal(payload)
	} else if len(event) > 0 {
		return fmt.Errorf("時刻で動くスケジュールにはeventを指定できません")
	} else {
		event = clockEvent(time.Now())
	}
	if err := s.run(ctx, Delivery{ID: schedule.ID, ActionID: schedule.ActionID, Event: event, Test: true}); err != nil {
		return fmt.Errorf("%w: %v", ErrTestExecution, err)
	}
	return nil
}

type Service struct {
	mu      sync.Mutex
	store   *Store
	deliver func(context.Context, Delivery) error
	// sources は trigger.source に指定できる記録の Source と説明。main が購読可能な記録を送る側と揃える。
	sources    map[string]string
	actionList func() []actions.Action
}

// SetActions はアクションの既存一覧を参照する。保存形式にはアクションのIDだけを持つ。
func (s *Service) SetActions(list func() []actions.Action) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.actionList = list
}
func (s *Service) ResolveAction(id string) (actions.Action, error) {
	s.mu.Lock()
	list := s.actionList
	s.mu.Unlock()
	if list == nil {
		return actions.Action{}, fmt.Errorf("アクション一覧を利用できません")
	}
	return actions.ScheduledAction(list(), id)
}

// SetSources は trigger.source に指定できる記録の Source を設定する。
func (s *Service) SetSources(sources map[string]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sources = make(map[string]string, len(sources))
	for name, description := range sources {
		s.sources[name] = description
	}
}

// Sources は trigger.source に指定できる記録の Source と説明を返す。
func (s *Service) Sources() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	sources := make(map[string]string, len(s.sources))
	for name, description := range s.sources {
		sources[name] = description
	}
	return sources
}

// checkSource は、登録・更新するスケジュールの Source が購読できるものかを確かめる。
// 読み込み時は確かめない（一覧を減らしても、既存のスケジュールが読めなくならないように）。
func (s *Service) checkSource(spec Spec) error {
	if spec.Trigger.Source == "" {
		return nil
	}
	sources := s.Sources()
	if _, ok := sources[spec.Trigger.Source]; ok {
		return nil
	}
	names := make([]string, 0, len(sources))
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)
	return fmt.Errorf("購読できないsourceです（指定できるもの: %s）", strings.Join(names, "、"))
}

func New(path string, deliver func(context.Context, Delivery) error) (*Service, error) {
	store, err := NewStore(path)
	if err != nil {
		return nil, err
	}
	return &Service{store: store, deliver: deliver}, nil
}
func validate(spec Spec, now time.Time, creating bool) (Spec, error) {
	spec.ActionID = strings.TrimSpace(spec.ActionID)
	if spec.ActionID == "" {
		return spec, fmt.Errorf("action_idを指定してください")
	}
	if spec.Trigger.Timezone == "" {
		spec.Trigger.Timezone = "Asia/Tokyo"
	}
	next, err := spec.Trigger.next(now, creating)
	if err != nil {
		return spec, err
	}
	if spec.Trigger.AfterSeconds != 0 {
		spec.Trigger.At = next
		spec.Trigger.AfterSeconds = 0
	}
	return spec, nil
}
func (s *Service) List() []Schedule { return s.store.List() }
func (s *Service) Create(spec Spec, now time.Time) (Schedule, error) {
	spec, err := validate(spec, now, true)
	if err != nil {
		return Schedule{}, err
	}
	if err := s.checkSource(spec); err != nil {
		return Schedule{}, err
	}
	if _, err := s.ResolveAction(spec.ActionID); err != nil {
		return Schedule{}, err
	}
	next, _ := spec.Trigger.next(now, false)
	schedule := Schedule{ID: uuid.NewString(), Spec: spec, NextRunAt: next, LastStatus: "scheduled"}
	return s.store.create(schedule)
}
func (s *Service) Update(id string, spec Spec, now time.Time) (Schedule, error) {
	spec, err := validate(spec, now, true)
	if err != nil {
		return Schedule{}, err
	}
	if err := s.checkSource(spec); err != nil {
		return Schedule{}, err
	}
	if _, err := s.ResolveAction(spec.ActionID); err != nil {
		return Schedule{}, err
	}
	next, _ := spec.Trigger.next(now, false)
	return s.store.update(id, spec, next)
}
func (s *Service) Delete(id string) error { return s.store.delete(id) }
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if err := s.RunDue(ctx, time.Now()); err != nil {
			fmt.Fprintf(os.Stderr, "スケジュールの実行: %v\n", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (s *Service) RunDue(ctx context.Context, now time.Time) error {
	due, err := s.store.takeDue(now)
	if err != nil {
		return err
	}
	// 実行済みの状態を先に保存し、再起動で同じ一度きりのスケジュールを繰り返さない。
	for _, schedule := range due {
		err := s.run(ctx, Delivery{ID: schedule.ID, ActionID: schedule.ActionID, Event: clockEvent(now)})
		if err != nil && schedule.Trigger.Cron == "" {
			// 削除済みの一度きりのスケジュールは一覧に残らないため、実行履歴に加えてログにも出す。
			fmt.Fprintf(os.Stderr, "スケジュールの実行失敗 id=%s action_id=%s: %v\n", schedule.ID, schedule.ActionID, err)
		}
		if saveErr := s.store.finish(schedule.ID, now, err); saveErr != nil {
			return saveErr
		}
	}
	return nil
}

// HandleRecord は、届いた購読可能な記録で動くスケジュール（source と、指定されていれば title が一致するもの）を順に動かす。
// payload はスクリプトの event 変数に渡す記録の中身。
func (s *Service) HandleRecord(ctx context.Context, source, title string, payload json.RawMessage, now time.Time) error {
	matched, err := s.store.takeMatching(source, title, now)
	if err != nil {
		return err
	}
	for _, schedule := range matched {
		err := s.run(ctx, Delivery{ID: schedule.ID, ActionID: schedule.ActionID, Event: payload})
		if saveErr := s.store.finish(schedule.ID, now, err); saveErr != nil {
			return saveErr
		}
	}
	return nil
}

func (s *Service) run(ctx context.Context, delivery Delivery) error {
	if s.deliver == nil {
		return fmt.Errorf("アクションの実行経路がありません")
	}
	return s.deliver(ctx, delivery)
}
