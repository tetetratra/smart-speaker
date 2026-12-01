package tts

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// Selector は音声生成ごとに参照するTTSの選択状態を共有します。
type Selector struct {
	mu           sync.RWMutex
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
func NewSelector(cfg Config) (*Selector, error) {
	if len(cfg.Providers) == 0 {
		return nil, fmt.Errorf("tts: providers is empty; set tts.providers in config.yaml")
	}
	s := &Selector{synthesizers: map[string]speechSynthesizer{}}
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
	s.selected = strings.TrimSpace(cfg.Provider)
	if s.selected == "" {
		s.selected = s.options[0].ID
	}
	if s.synthesizers[s.selected] == nil {
		return nil, fmt.Errorf("tts: provider %q is not in providers", s.selected)
	}
	return s, nil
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
	s.mu.Unlock()
	return s.Snapshot(), nil
}

func (s *Selector) current() speechSynthesizer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.synthesizers[s.selected]
}
