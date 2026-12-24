// Package schedules はスケジュールの機能をまとめる。スケジュールの保存と実行時刻の判定、会話中のツール、画面向けの HTTP API を持つ。アクションの実行は既存のスケジュール実行器が受け持つ。
package schedules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	s.mu.Lock()
	schedule, ok := s.schedules[id]
	s.mu.Unlock()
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
	mu        sync.Mutex
	path      string
	schedules map[string]Schedule
	deliver   func(context.Context, Delivery) error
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
	s := &Service{path: path, schedules: map[string]Schedule{}, deliver: deliver}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var schedules []Schedule
	if err = json.Unmarshal(data, &schedules); err != nil {
		return nil, fmt.Errorf("スケジュールの読み込み: %w", err)
	}
	if len(schedules) > 100 {
		return nil, fmt.Errorf("スケジュールが100件を超えています")
	}
	for _, schedule := range schedules {
		if schedule.ID == "" {
			return nil, fmt.Errorf("スケジュールのIDが空です")
		}
		if _, err := validate(schedule.Spec, time.Now(), false); err != nil {
			return nil, err
		}
		if _, exists := s.schedules[schedule.ID]; exists {
			return nil, fmt.Errorf("スケジュールのIDが重複しています")
		}
		s.schedules[schedule.ID] = schedule
	}
	return s, nil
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
func (s *Service) List() []Schedule { s.mu.Lock(); defer s.mu.Unlock(); return s.listLocked() }
func (s *Service) listLocked() []Schedule {
	schedules := make([]Schedule, 0, len(s.schedules))
	for _, j := range s.schedules {
		schedules = append(schedules, j)
	}
	sort.Slice(schedules, func(i, j int) bool {
		if schedules[i].NextRunAt.Equal(schedules[j].NextRunAt) {
			return schedules[i].ID < schedules[j].ID
		}
		return schedules[i].NextRunAt.Before(schedules[j].NextRunAt)
	})
	return schedules
}
func (s *Service) saveLocked() error {
	if s.path == "" {
		return fmt.Errorf("スケジュールの保存先がありません")
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.listLocked(), "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".schedules-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path)
}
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.schedules) >= 100 {
		return Schedule{}, fmt.Errorf("スケジュールは100件までです")
	}
	s.schedules[schedule.ID] = schedule
	if err := s.saveLocked(); err != nil {
		delete(s.schedules, schedule.ID)
		return Schedule{}, err
	}
	return schedule, nil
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
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.schedules[id]
	if !ok {
		return Schedule{}, os.ErrNotExist
	}
	schedule := old
	schedule.Spec = spec
	schedule.NextRunAt = next
	schedule.LastStatus = "scheduled"
	schedule.LastError = ""
	s.schedules[id] = schedule
	if err := s.saveLocked(); err != nil {
		s.schedules[id] = old
		return Schedule{}, err
	}
	return schedule, nil
}
func (s *Service) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.schedules[id]
	if !ok {
		return os.ErrNotExist
	}
	delete(s.schedules, id)
	if err := s.saveLocked(); err != nil {
		s.schedules[id] = old
		return err
	}
	return nil
}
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
	s.mu.Lock()
	var due []Schedule
	old := map[string]Schedule{}
	for _, schedule := range s.listLocked() {
		if schedule.NextRunAt.IsZero() || schedule.NextRunAt.After(now) {
			continue
		}
		due = append(due, schedule)
		old[schedule.ID] = schedule
		schedule.LastRunAt = now
		schedule.LastStatus = "queued"
		schedule.LastError = ""
		if schedule.Trigger.Cron == "" {
			// 日時指定のスケジュールは一度きりなので、実行時に一覧から削除する。
			delete(s.schedules, schedule.ID)
			continue
		}
		schedule.NextRunAt, _ = schedule.Trigger.next(now, false)
		s.schedules[schedule.ID] = schedule
	}
	if len(due) > 0 {
		if err := s.saveLocked(); err != nil {
			for id, j := range old {
				s.schedules[id] = j
			}
			s.mu.Unlock()
			return err
		}
	}
	s.mu.Unlock()
	// 実行済みの状態を先に保存し、再起動で同じ一度きりのスケジュールを繰り返さない。
	for _, schedule := range due {
		err := s.run(ctx, Delivery{ID: schedule.ID, ActionID: schedule.ActionID, Event: clockEvent(now)})
		if err != nil && schedule.Trigger.Cron == "" {
			// 削除済みの一度きりのスケジュールは一覧に残らないため、実行履歴に加えてログにも出す。
			fmt.Fprintf(os.Stderr, "スケジュールの実行失敗 id=%s action_id=%s: %v\n", schedule.ID, schedule.ActionID, err)
		}
		if saveErr := s.finish(schedule.ID, now, err); saveErr != nil {
			return saveErr
		}
	}
	return nil
}

// HandleRecord は、届いた購読可能な記録で動くスケジュール（source と、指定されていれば title が一致するもの）を順に動かす。
// payload はスクリプトの event 変数に渡す記録の中身。
func (s *Service) HandleRecord(ctx context.Context, source, title string, payload json.RawMessage, now time.Time) error {
	s.mu.Lock()
	var matched []Schedule
	for _, schedule := range s.listLocked() {
		if schedule.Trigger.Source != source || (schedule.Trigger.Title != "" && schedule.Trigger.Title != title) {
			continue
		}
		schedule.LastRunAt = now
		schedule.LastStatus = "queued"
		schedule.LastError = ""
		s.schedules[schedule.ID] = schedule
		matched = append(matched, schedule)
	}
	if len(matched) > 0 {
		if err := s.saveLocked(); err != nil {
			s.mu.Unlock()
			return err
		}
	}
	s.mu.Unlock()
	for _, schedule := range matched {
		err := s.run(ctx, Delivery{ID: schedule.ID, ActionID: schedule.ActionID, Event: payload})
		if saveErr := s.finish(schedule.ID, now, err); saveErr != nil {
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

// finish は、now に動かしたスケジュールの結果を記録する。その間に更新・削除されたスケジュールには触らない。
func (s *Service) finish(id string, now time.Time, err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.schedules[id]
	if !ok || !current.LastRunAt.Equal(now) {
		return nil
	}
	current.LastStatus = "succeeded"
	if err != nil {
		current.LastStatus = "failed"
		current.LastError = err.Error()
	}
	s.schedules[id] = current
	return s.saveLocked()
}
