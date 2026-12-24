// Package actions は自作アクションの保存と、内蔵アクションを含む一覧を扱う。
package actions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/tools/javascript"
)

type Spec struct {
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	ShortDescription string          `json:"short_description"`
	Tags             []string        `json:"tags"`
	Parameters       json.RawMessage `json:"parameters"`
	Script           string          `json:"script"`
	AICallable       bool            `json:"ai_callable"`
}
type Action struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	NameConflict bool   `json:"name_conflict,omitempty"`
	Spec
}
type Store struct {
	mu      sync.Mutex
	path    string
	actions map[string]Action
	// Builtins は登録済みツールの最新の名前を返す。MCP接続後も名前の重複を検出する。
	Builtins func() []string
}

func New(path string) (*Store, error) {
	s := &Store{path: path, actions: map[string]Action{}}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Action
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	for _, a := range list {
		if a.ID == "" {
			return nil, fmt.Errorf("アクションのIDが空です")
		}
		if _, exists := s.actions[a.ID]; exists {
			return nil, fmt.Errorf("アクションのIDが重複しています")
		}
		if err := validate(a.Spec); err != nil {
			return nil, err
		}
		for _, prior := range s.actions {
			if prior.Name == a.Name {
				return nil, fmt.Errorf("アクション名が重複しています: %s", a.Name)
			}
		}
		a.Kind = "custom"
		a.Tags = normalizeTags(a.Tags)
		s.actions[a.ID] = a
	}
	return s, nil
}

func schema(raw json.RawMessage) (*jsonschema.Resolved, error) {
	var value jsonschema.Schema
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	if value.Type != "object" {
		return nil, fmt.Errorf("引数定義のtypeはobjectを指定してください")
	}
	return value.Resolve(nil)
}
func validate(spec Spec) error {
	if !javascript.ValidName(spec.Name) {
		return fmt.Errorf("名前はJavaScriptで呼べる64文字以内の英数字とアンダースコアで指定してください（数字開始や予約語は使えません）")
	}
	if strings.TrimSpace(spec.Description) == "" || len(spec.Description) > 8192 {
		return fmt.Errorf("説明は1〜8192バイトで指定してください")
	}
	if strings.TrimSpace(spec.Script) == "" || len(spec.Script) > 32768 {
		return fmt.Errorf("スクリプトは1〜32768バイトで指定してください")
	}
	if _, err := schema(spec.Parameters); err != nil {
		return fmt.Errorf("引数定義: %w", err)
	}
	if _, err := javascript.Compile(javascript.Body(spec.Script)); err != nil {
		return fmt.Errorf("スクリプトの構文: %w", err)
	}
	return nil
}

// normalizeTags は空白だけのタグと重複を取り除き、未設定も空配列にそろえる。
func normalizeTags(tags []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag != "" && !seen[tag] {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	return out
}

func (s *Store) List() []Action {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listLocked()
}
func (s *Store) listLocked() []Action {
	list := make([]Action, 0, len(s.actions))
	for _, a := range s.actions {
		a.Parameters = append(json.RawMessage(nil), a.Parameters...)
		a.Tags = append([]string{}, a.Tags...)
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}
func (s *Store) Save(id string, spec Spec) (Action, error) {
	if err := validate(spec); err != nil {
		return Action{}, err
	}
	if s.Builtins != nil {
		for _, name := range s.Builtins() {
			if name == spec.Name {
				return Action{}, fmt.Errorf("内蔵アクションと名前が重複しています: %s", name)
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id != "" {
		if _, ok := s.actions[id]; !ok {
			return Action{}, os.ErrNotExist
		}
	}
	for key, a := range s.actions {
		if key != id && a.Name == spec.Name {
			return Action{}, fmt.Errorf("アクション名が重複しています: %s", spec.Name)
		}
	}
	if id == "" {
		id = uuid.NewString()
	}
	old, exists := s.actions[id]
	// 旧クライアントがタグを省略した更新では既存のタグを保持する。空配列はタグを消す。
	if spec.Tags == nil && exists {
		spec.Tags = old.Tags
	}
	spec.Tags = normalizeTags(spec.Tags)
	spec.Parameters = append(json.RawMessage(nil), spec.Parameters...)
	a := Action{ID: id, Kind: "custom", Spec: spec}
	s.actions[id] = a
	if err := s.saveLocked(); err != nil {
		if exists {
			s.actions[id] = old
		} else {
			delete(s.actions, id)
		}
		return Action{}, err
	}
	a.Tags = append([]string{}, a.Tags...)
	return a, nil
}
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.actions[id]
	if !ok {
		return os.ErrNotExist
	}
	delete(s.actions, id)
	if err := s.saveLocked(); err != nil {
		s.actions[id] = old
		return err
	}
	return nil
}
func (s *Store) saveLocked() error {
	if s.path == "" {
		return fmt.Errorf("アクションの保存先がありません")
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.listLocked(), "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.path), ".actions-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err != nil {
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
