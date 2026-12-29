package tts

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

// Selector はグローバル設定の選択と、設定済みの音声合成の候補を結び付けます。
type Selector struct {
	settings     *globalsettings.Store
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
func NewSelector(cfg Config, settings *globalsettings.Store) (*Selector, error) {
	if len(cfg.Providers) == 0 {
		return nil, fmt.Errorf("tts: providers is empty; set tts.providers in config.yaml")
	}
	s := &Selector{settings: settings, synthesizers: map[string]speechSynthesizer{}}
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
	return s, nil
}

// selected は保存していたIDが現在の候補一覧からなくなっていれば、先頭を選ぶ。
// 既定値で保存ファイルは置き換えない。
func (s *Selector) selected() string {
	if saved := s.settings.TTSProvider(); s.synthesizers[saved] != nil {
		return saved
	}
	return s.options[0].ID
}

func (s *Selector) Snapshot() Selection {
	return Selection{Provider: s.selected(), Providers: append([]ProviderOption(nil), s.options...)}
}

func (s *Selector) Select(provider string) (Selection, error) {
	provider = strings.TrimSpace(provider)
	if s.synthesizers[provider] == nil {
		return Selection{}, fmt.Errorf("選択できないTTSです。サーバーの設定を確認してください")
	}
	s.settings.SetTTSProvider(provider)
	return s.Snapshot(), nil
}

func (s *Selector) current() speechSynthesizer {
	return s.synthesizers[s.selected()]
}
