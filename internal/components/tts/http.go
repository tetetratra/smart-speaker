package tts

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// httpSynthesizer は、設定した URL のアダプタに合成を頼む。
type httpSynthesizer struct {
	id     string
	url    string
	client *http.Client
}

func (s *httpSynthesizer) Name() string {
	return s.id
}

func (s *httpSynthesizer) SynthesizeSpeech(ctx context.Context, text string) (synthesizedSpeech, error) {
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return synthesizedSpeech{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return synthesizedSpeech{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return synthesizedSpeech{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return synthesizedSpeech{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return synthesizedSpeech{}, fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	pcm, err := extractPCMFromWAV(data)
	if err != nil {
		return synthesizedSpeech{}, err
	}
	return synthesizedSpeech{PCM: pcm}, nil
}
