package tts

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Selector は音声生成ごとに参照するTTSの選択状態を共有します。
// 選択は StorePath のファイルに保存し、再起動後も引き継ぎます。
type Selector struct {
	mu           sync.RWMutex
	path         string
	selected     string
	options      []ProviderOption
	synthesizers map[string]speechSynthesizer
}

type ProviderOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Creditは、そのTTSを使うときに画面へ表示するクレジット表記。不要なTTSでは空。
	Credit string `json:"credit,omitempty"`
}

type Selection struct {
	Provider  string           `json:"provider"`
	Providers []ProviderOption `json:"providers"`
}

// NewSelector は設定の Providers から、選べる音声合成の一覧を作る。
// 設定の誤りに起動時に気づけるよう、ID や URL がおかしければエラーにする。
// 保存した選択があればそれを選び、なければ（一覧にない場合も）先頭を選ぶ。
func NewSelector(cfg Config) (*Selector, error) {
	if len(cfg.Providers) == 0 {
		return nil, fmt.Errorf("tts: providers is empty; set tts.providers in config.yaml")
	}
	s := &Selector{path: cfg.StorePath, synthesizers: map[string]speechSynthesizer{}}
	client := &http.Client{}
	for _, p := range cfg.Providers {
		id := strings.TrimSpace(p.ID)
		if id == "" {
			return nil, fmt.Errorf("tts: provider id is required")
		}
		if _, ok := s.synthesizers[id]; ok {
			return nil, fmt.Errorf("tts: provider id %q is duplicated", id)
		}
		rawURL := strings.TrimSpace(p.URL)
		u, err := url.Parse(rawURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("tts: provider %q: url must be an absolute http(s) URL: %q", id, rawURL)
		}
		label := strings.TrimSpace(p.Label)
		if label == "" {
			label = id
		}
		s.options = append(s.options, ProviderOption{ID: id, Label: label, Credit: strings.TrimSpace(p.Credit)})
		s.synthesizers[id] = &httpSynthesizer{id: id, url: rawURL, client: client}
	}
	saved, err := loadSelection(cfg.StorePath)
	if err != nil {
		return nil, err
	}
	s.selected = s.options[0].ID
	if s.synthesizers[saved] != nil {
		s.selected = saved
	}
	return s, nil
}

func loadSelection(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("tts: 保存した選択を読めません: %w", err)
	}
	var saved struct {
		Provider string `json:"provider"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return "", fmt.Errorf("tts: 保存した選択を解釈できません（%s）: %w", path, err)
	}
	return saved.Provider, nil
}

func (s *Selector) Snapshot() Selection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Selection{Provider: s.selected, Providers: append([]ProviderOption(nil), s.options...)}
}

func (s *Selector) Select(provider string) (Selection, error) {
	provider = strings.TrimSpace(provider)
	s.mu.Lock()
	if s.synthesizers[provider] == nil {
		s.mu.Unlock()
		return Selection{}, fmt.Errorf("選択できないTTSです。サーバーの設定を確認してください")
	}
	s.selected = provider
	// ファイルへ保存できなくても、メモリ上の選択は変えたままにする（切り替えは止めない）。
	if err := s.saveLocked(); err != nil {
		log.Printf("tts: 選択を保存できません: %v", err)
	}
	s.mu.Unlock()
	return s.Snapshot(), nil
}

func (s *Selector) saveLocked() error {
	if s.path == "" {
		return nil
	}
	data, err := json.MarshalIndent(map[string]string{"provider": s.selected}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Selector) current() speechSynthesizer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.synthesizers[s.selected]
}
