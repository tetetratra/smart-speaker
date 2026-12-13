// Package participants は、名乗ってきた会話相手と、頭脳AIが選べる返答先の一覧を保存する。
package participants

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

type Store struct {
	mu    sync.RWMutex
	path  string
	names []string
}

func NewStore(path string) (*Store, error) {
	s := &Store{path: path, names: []string{}}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.names); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) Names() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string{}, s.names...)
}

// Register は同じ名前を重ねずに保存する。保存できた名前だけを返答先に公開する。
func (s *Store) Register(name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("senderに会話相手の名前を指定してください")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Contains(s.names, name) {
		return nil
	}
	names := append(append([]string{}, s.names...), name)
	raw, err := json.MarshalIndent(names, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(s.path), ".participants-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(raw); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), s.path); err != nil {
		return err
	}
	s.names = names
	return nil
}
