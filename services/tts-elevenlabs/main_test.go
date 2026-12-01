package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func post(h http.Handler, target, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, target, strings.NewReader(body)))
	return rec
}

func TestHandlerSynthesizesAndWrapsPCMInWAV(t *testing.T) {
	pcm := []byte{1, 2, 3, 4}
	var gotBody map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/text-to-speech/voice-1/stream" || r.URL.Query().Get("output_format") != "pcm_24000" {
			t.Errorf("url = %s", r.URL)
		}
		if r.Header.Get("xi-api-key") != "local-test" {
			t.Errorf("xi-api-key = %q", r.Header.Get("xi-api-key"))
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Error(err)
		}
		_, _ = w.Write(pcm)
	}))
	defer api.Close()
	h := &handler{apiBase: api.URL, apiKey: "local-test", client: api.Client()}

	rec := post(h, "/tts?voice_id=voice-1", `{"text":"こんにちは"}`)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "audio/wav" {
		t.Fatalf("response = %d %q: %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}
	if gotBody["text"] != "こんにちは" || gotBody["model_id"] != "eleven_v3" || gotBody["language_code"] != "ja" {
		t.Errorf("body = %v", gotBody)
	}
	wantSettings := map[string]any{"stability": 1.0, "similarity_boost": 0.8, "speed": 1.2, "use_speaker_boost": true}
	if !reflect.DeepEqual(gotBody["voice_settings"], wantSettings) {
		t.Errorf("voice_settings = %v, want %v", gotBody["voice_settings"], wantSettings)
	}
	wav := rec.Body.Bytes()
	if len(wav) != 44+len(pcm) || string(wav[0:4]) != "RIFF" || string(wav[8:16]) != "WAVEfmt " || string(wav[36:40]) != "data" {
		t.Fatalf("wav header = %q", wav)
	}
	if got := binary.LittleEndian.Uint32(wav[24:28]); got != 24000 {
		t.Errorf("sample rate = %d", got)
	}
	if got := binary.LittleEndian.Uint16(wav[22:24]); got != 1 {
		t.Errorf("channels = %d", got)
	}
	if got := binary.LittleEndian.Uint16(wav[34:36]); got != 16 {
		t.Errorf("bits per sample = %d", got)
	}
	if !bytes.Equal(wav[44:], pcm) {
		t.Errorf("pcm = %v, want %v", wav[44:], pcm)
	}
}

func TestHandlerUsesModelFromQuery(t *testing.T) {
	var model any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		model = body["model_id"]
	}))
	defer api.Close()
	h := &handler{apiBase: api.URL, apiKey: "local-test", client: api.Client()}

	if rec := post(h, "/tts?voice_id=v&model=eleven_flash_v2_5", `{"text":"a"}`); rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if model != "eleven_flash_v2_5" {
		t.Fatalf("model_id = %v", model)
	}
}

func TestHandlerReturnsAPIError(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"detail":"invalid voice"}`, http.StatusNotFound)
	}))
	defer api.Close()
	h := &handler{apiBase: api.URL, apiKey: "local-test", client: api.Client()}

	rec := post(h, "/tts?voice_id=v", `{"text":"a"}`)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "invalid voice") {
		t.Fatalf("response = %d %q", rec.Code, rec.Body.String())
	}
}

func TestHandlerRejectsBadRequests(t *testing.T) {
	for _, tt := range []struct {
		name, method, target, body, apiKey string
		status                             int
	}{
		{"GET", http.MethodGet, "/tts?voice_id=v", "", "local-test", http.StatusMethodNotAllowed},
		{"APIキーなし", http.MethodPost, "/tts?voice_id=v", `{"text":"a"}`, "", http.StatusInternalServerError},
		{"voice_idなし", http.MethodPost, "/tts", `{"text":"a"}`, "local-test", http.StatusBadRequest},
		{"JSONでない", http.MethodPost, "/tts?voice_id=v", "text", "local-test", http.StatusBadRequest},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := &handler{apiBase: "http://127.0.0.1:1", apiKey: tt.apiKey, client: http.DefaultClient}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body)))
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
		})
	}
}
