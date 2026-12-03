package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/tetetratra/smart-speaker/internal/app"
)

// maxTranscribeBytes は、文字起こしに受け付ける音声の大きさの上限。OpenAI の文字起こし API の上限（25 MB）に合わせる。
const maxTranscribeBytes = 25 << 20

// registerTranscribeAPI は、チャット画面で録音した声を文字にする POST /api/transcribe を登録する。
// 音声（multipart の file）を OpenAI の文字起こし API にそのまま渡し、{"text": "..."} を返す。
// 文字にした結果は画面の入力欄に入れるだけで、会話には入れない（送るかはユーザーが決める）。
func registerTranscribeAPI(mux *http.ServeMux, apiKey string, cfg app.TranscriptionConfig, client *http.Client) {
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = "https://api.openai.com/v1/audio/transcriptions"
	}
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	mux.HandleFunc("/api/transcribe", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		// multipart の区切りなどの分だけ、音声の上限より少し大きく受ける。
		r.Body = http.MaxBytesReader(w, r.Body, maxTranscribeBytes+1<<20)
		file, header, err := r.FormFile("file")
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "音声が大きすぎます", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "音声のファイル（file）を指定してください", http.StatusBadRequest)
			return
		}
		defer file.Close()
		text, err := transcribe(r, client, endpoint, apiKey, cfg.Model, header.Filename, header.Header.Get("Content-Type"), file)
		if err != nil {
			log.Printf("transcribe: %v", err)
			http.Error(w, "文字起こしに失敗しました", http.StatusBadGateway)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"text": text})
	})
}

// transcribe は、音声を OpenAI の文字起こし API に送り、文字にした結果を返す。
// API は形式をファイル名の拡張子と Content-Type で見分けるので、画面から届いたものをそのまま渡す。
func transcribe(r *http.Request, client *http.Client, endpoint, apiKey, model, filename, contentType string, audio io.Reader) (string, error) {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("model", model); err != nil {
		return "", err
	}
	part, err := form.CreatePart(fileHeader(filename, contentType))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, audio); err != nil {
		return "", err
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", form.FormDataContentType())
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d: %s", res.StatusCode, data)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", err
	}
	return out.Text, nil
}

// fileHeader は、multipart の file の部分のヘッダーを作る。
func fileHeader(filename, contentType string) map[string][]string {
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return map[string][]string{
		"Content-Disposition": {fmt.Sprintf(`form-data; name="file"; filename=%q`, filename)},
		"Content-Type":        {contentType},
	}
}
