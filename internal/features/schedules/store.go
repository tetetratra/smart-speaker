package schedules

import (
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/tetetratra/smart-speaker/internal/states/statefile"
)

// Store はスケジュール定義・次回実行時刻・実行結果の正本を管理する。
// 期限到来時の取り出しと永続化を一つの処理で行い、実行そのものはServiceに任せる。
type Store struct {
	mu        sync.Mutex
	path      string
	schedules map[string]Schedule
}

func NewStore(path string) (*Store, error) {
	s := &Store{path: path, schedules: map[string]Schedule{}}
	var schedules []Schedule
	err := statefile.ReadJSON(path, &schedules)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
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
func (s *Store) get(id string) (Schedule, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.schedules[id]
	return value, ok
}

func (s *Store) List() []Schedule { s.mu.Lock(); defer s.mu.Unlock(); return s.listLocked() }
func (s *Store) listLocked() []Schedule {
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
func (s *Store) saveLocked() error {
	if s.path == "" {
		return fmt.Errorf("スケジュールの保存先がありません")
	}
	return statefile.WriteJSON(s.path, s.listLocked(), true)
}
func (s *Store) create(schedule Schedule) (Schedule, error) {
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
func (s *Store) update(id string, spec Spec, next time.Time) (Schedule, error) {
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
func (s *Store) delete(id string) error {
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
func (s *Store) takeDue(now time.Time) ([]Schedule, error) {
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
			return nil, err
		}
	}
	s.mu.Unlock()
	return due, nil
}
func (s *Store) takeMatching(source, title string, now time.Time) ([]Schedule, error) {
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
			return nil, err
		}
	}
	s.mu.Unlock()
	return matched, nil
}

// finish は、now に動かしたスケジュールの結果を記録する。その間に更新・削除されたスケジュールには触らない。
func (s *Store) finish(id string, now time.Time, err error) error {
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
