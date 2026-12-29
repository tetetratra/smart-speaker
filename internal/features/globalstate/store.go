// Package globalstate は、全端末で共有するユーザー定義のJSON値を管理する。
// グローバル設定や長期メモリとは異なり、キーはユーザーや自作アクションが明示的に指定する。
package globalstate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tetetratra/smart-speaker/internal/states/statefile"
)

type Record struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type SetResult struct {
	State    Record  `json:"state"`
	Previous *Record `json:"previous"`
	Changed  bool    `json:"changed"`
}

type Store struct {
	mu      sync.RWMutex
	path    string
	records map[string]Record
}

type filePayload struct {
	Version int      `json:"version"`
	Records []Record `json:"records"`
}

func NewStore(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("グローバル状態の保存先が空です")
	}
	s := &Store{path: path, records: map[string]Record{}}
	var payload filePayload
	if err := statefile.ReadJSON(path, &payload); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, err
	}
	if payload.Version != 1 {
		return nil, fmt.Errorf("未対応のグローバル状態の保存形式: %d", payload.Version)
	}
	for _, r := range payload.Records {
		if err := validateKey(r.Key); err != nil {
			return nil, err
		}
		if _, exists := s.records[r.Key]; exists {
			return nil, fmt.Errorf("グローバル状態のキーが重複しています: %s", r.Key)
		}
		value, err := normalize(r.Value)
		if err != nil {
			return nil, err
		}
		r.Value = value
		s.records[r.Key] = r
	}
	return s, nil
}

func validateKey(key string) error {
	if strings.TrimSpace(key) == "" || key != strings.TrimSpace(key) {
		return errors.New("キーには前後の空白のない空でない文字列を指定してください")
	}
	return nil
}

// normalize はオブジェクトのキー順・JSONの空白に依存せず同じ値を比較できるようにする。
func normalize(value json.RawMessage) (json.RawMessage, error) {
	if !json.Valid(value) {
		return nil, errors.New("有効なJSON値を指定してください")
	}
	var decoded any
	d := json.NewDecoder(bytes.NewReader(value))
	d.UseNumber()
	if err := d.Decode(&decoded); err != nil {
		return nil, err
	}
	return json.Marshal(decoded)
}

func clone(r Record) Record { r.Value = bytes.Clone(r.Value); return r }

func sortedRecords(records map[string]Record) []Record {
	out := make([]Record, 0, len(records))
	for _, r := range records {
		out = append(out, clone(r))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func (s *Store) Snapshot() []Record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return sortedRecords(s.records)
}

func (s *Store) Get(key string) (Record, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.records[key]
	return clone(r), ok
}

func (s *Store) saveLocked(records map[string]Record) error {
	return statefile.WriteJSON(s.path, filePayload{Version: 1, Records: sortedRecords(records)}, true)
}

func copyRecords(records map[string]Record) map[string]Record {
	out := make(map[string]Record, len(records))
	for k, r := range records {
		out[k] = r
	}
	return out
}

// Set は比較・更新・永続化を同じロック内で行う。値が同じ場合は書き込まず、
// 更新日時も変更しない。失敗時は以前の正本を維持する。
func (s *Store) Set(key string, value json.RawMessage) (SetResult, error) {
	if err := validateKey(key); err != nil {
		return SetResult{}, err
	}
	value, err := normalize(value)
	if err != nil {
		return SetResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var previous *Record
	if r, ok := s.records[key]; ok {
		p := clone(r)
		previous = &p
		if bytes.Equal(r.Value, value) {
			return SetResult{State: clone(r), Previous: previous, Changed: false}, nil
		}
	}
	record := Record{Key: key, Value: value, UpdatedAt: time.Now().UTC()}
	next := copyRecords(s.records)
	next[key] = record
	if err := s.saveLocked(next); err != nil {
		return SetResult{}, err
	}
	s.records = next
	return SetResult{State: clone(record), Previous: previous, Changed: true}, nil
}

func (s *Store) Delete(key string) (bool, error) {
	if err := validateKey(key); err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.records[key]; !ok {
		return false, nil
	}
	next := copyRecords(s.records)
	delete(next, key)
	if err := s.saveLocked(next); err != nil {
		return false, err
	}
	s.records = next
	return true, nil
}
