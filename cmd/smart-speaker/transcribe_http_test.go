package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/app"
)

// 画面から届いた音声を、ファイル名と形式ごと文字起こし API に渡し、文字にした結果を返す。
// 音声がないときは 400、API が失敗したときは 502 を返す。
func TestTranscribeAPI(t *testing.T) {
	var got struct {
		auth, model, filename, contentType, audio string
	}
	fail := false
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		got.auth = r.Header.Get("Authorization")
		got.model = r.FormValue("model")
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			return
		}
		data, _ := io.ReadAll(file)
		got.filename, got.contentType, got.audio = header.Filename, header.Header.Get("Content-Type"), string(data)
		_, _ = w.Write([]byte(`{"text":"明日の予定は？","usage":{"type":"tokens"}}`))
	}))
	defer api.Close()
	mux := http.NewServeMux()
	registerTranscribeAPI(mux, "test-key", app.TranscriptionConfig{Model: "gpt-transcribe", Endpoint: api.URL}, api.Client())

	post := func(withFile bool) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		if withFile {
			part, _ := form.CreatePart(fileHeader("voice.m4a", "audio/mp4"))
			_, _ = part.Write([]byte("音声"))
		}
		_ = form.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/transcribe", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := post(true)
	var res struct{ Text string }
	if err := json.Unmarshal(rec.Body.Bytes(), &res); rec.Code != http.StatusOK || err != nil || res.Text != "明日の予定は？" {
		t.Fatal(rec.Code, rec.Body.String())
	}
	if got.auth != "Bearer test-key" || got.model != "gpt-transcribe" || got.filename != "voice.m4a" || got.contentType != "audio/mp4" || got.audio != "音声" {
		t.Fatal(got)
	}
	if rec := post(false); rec.Code != http.StatusBadRequest {
		t.Fatal(rec.Code)
	}
	fail = true
	if rec := post(true); rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "boom") {
		t.Fatal(rec.Code, rec.Body.String())
	}
	req := httptest.NewRequest(http.MethodGet, "/api/transcribe", nil)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatal(rec.Code)
	}
}
