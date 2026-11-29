package tts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPSynthesizerPostsTextAndReturnsPCM(t *testing.T) {
	pcm := []byte{1, 2, 3, 4}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/tts" || r.URL.Query().Get("speaker") != "3" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["text"] != "こんにちは" {
			t.Errorf("body = %v, err = %v", body, err)
		}
		_, _ = w.Write(testWAV(t, wavOptions{PCM: pcm}))
	}))
	defer server.Close()

	synth := &httpSynthesizer{id: "voicevox", url: server.URL + "/tts?speaker=3", client: server.Client()}
	got, err := synth.SynthesizeSpeech(context.Background(), "こんにちは")
	if err != nil {
		t.Fatal(err)
	}
	if string(got.PCM) != string(pcm) {
		t.Fatalf("pcm = %v, want %v", got.PCM, pcm)
	}
}

func TestHTTPSynthesizerReturnsAdapterError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "engine is not ready", http.StatusBadGateway)
	}))
	defer server.Close()

	synth := &httpSynthesizer{id: "voicevox", url: server.URL, client: server.Client()}
	_, err := synth.SynthesizeSpeech(context.Background(), "こんにちは")
	if err == nil || !strings.Contains(err.Error(), "502") || !strings.Contains(err.Error(), "engine is not ready") {
		t.Fatalf("error = %v, want status and body", err)
	}
}

func TestHTTPSynthesizerRejectsUnsupportedWAV(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(testWAV(t, wavOptions{SampleRate: 48000}))
	}))
	defer server.Close()

	synth := &httpSynthesizer{id: "voicevox", url: server.URL, client: server.Client()}
	_, err := synth.SynthesizeSpeech(context.Background(), "こんにちは")
	if err == nil || !strings.Contains(err.Error(), "sample rate") {
		t.Fatalf("error = %v, want sample rate error", err)
	}
}
