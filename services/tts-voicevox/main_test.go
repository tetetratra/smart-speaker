package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeEngine は VOICEVOX Engine の /audio_query と /synthesis の代わり。
// synthesis に届いたクエリと speaker を記録する。
type fakeEngine struct {
	synthesisQuery   map[string]any
	synthesisSpeaker string
}

func (f *fakeEngine) server(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/audio_query":
			if r.URL.Query().Get("text") != "こんにちは" {
				t.Errorf("text = %q", r.URL.Query().Get("text"))
			}
			if r.URL.Query().Get("speaker") == "999" {
				http.Error(w, `{"detail":"該当するスタイルがありません"}`, http.StatusUnprocessableEntity)
				return
			}
			_, _ = w.Write([]byte(`{"speedScale":1.0,"outputSamplingRate":48000,"outputStereo":true,"kana":"abc"}`))
		case "/synthesis":
			f.synthesisSpeaker = r.URL.Query().Get("speaker")
			if err := json.NewDecoder(r.Body).Decode(&f.synthesisQuery); err != nil {
				t.Error(err)
			}
			_, _ = w.Write([]byte("RIFF-wav"))
		default:
			http.NotFound(w, r)
		}
	}))
}

func post(h http.Handler, target, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, target, strings.NewReader(body)))
	return rec
}

func TestHandlerSynthesizesWithSpeakerAndSpeed(t *testing.T) {
	engine := &fakeEngine{}
	server := engine.server(t)
	defer server.Close()
	h := &handler{engineURL: server.URL, client: server.Client()}

	rec := post(h, "/tts?speaker=3&speed=1.25", `{"text":"こんにちは"}`)
	if rec.Code != http.StatusOK || rec.Body.String() != "RIFF-wav" || rec.Header().Get("Content-Type") != "audio/wav" {
		t.Fatalf("response = %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	if engine.synthesisSpeaker != "3" {
		t.Errorf("speaker = %q, want 3", engine.synthesisSpeaker)
	}
	want := map[string]any{"speedScale": 1.25, "outputSamplingRate": 24000.0, "outputStereo": false, "kana": "abc"}
	for key, value := range want {
		if engine.synthesisQuery[key] != value {
			t.Errorf("%s = %v, want %v", key, engine.synthesisQuery[key], value)
		}
	}
}

func TestHandlerKeepsEngineSpeedAndDefaultsSpeaker(t *testing.T) {
	engine := &fakeEngine{}
	server := engine.server(t)
	defer server.Close()
	h := &handler{engineURL: server.URL, client: server.Client()}

	if rec := post(h, "/tts", `{"text":"こんにちは"}`); rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if engine.synthesisSpeaker != "1" {
		t.Errorf("speaker = %q, want 1", engine.synthesisSpeaker)
	}
	if engine.synthesisQuery["speedScale"] != 1.0 {
		t.Errorf("speedScale = %v, want 1.0（Engine の値のまま）", engine.synthesisQuery["speedScale"])
	}
}

func TestHandlerReturnsEngineError(t *testing.T) {
	engine := &fakeEngine{}
	server := engine.server(t)
	defer server.Close()
	h := &handler{engineURL: server.URL, client: server.Client()}

	rec := post(h, "/tts?speaker=999", `{"text":"こんにちは"}`)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "422") {
		t.Fatalf("response = %d %q, want 502 with engine status", rec.Code, rec.Body.String())
	}
}

func TestHandlerRejectsBadRequests(t *testing.T) {
	h := &handler{engineURL: "http://127.0.0.1:1", client: http.DefaultClient}
	for _, tt := range []struct {
		name, method, target, body string
		status                     int
	}{
		{"GET", http.MethodGet, "/tts", "", http.StatusMethodNotAllowed},
		{"JSONでない", http.MethodPost, "/tts", "text", http.StatusBadRequest},
		{"speedが数値でない", http.MethodPost, "/tts?speed=fast", `{"text":"a"}`, http.StatusBadRequest},
		{"speedが0", http.MethodPost, "/tts?speed=0", `{"text":"a"}`, http.StatusBadRequest},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body)))
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
		})
	}
}
