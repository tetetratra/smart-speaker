// tts-voicevox は、smart-speaker の音声合成のプロトコルを VOICEVOX Engine の API に変換するアダプタ。
// VOICEVOX Engine と同じコンテナで動かす（Dockerfile・entrypoint.sh を参照）。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

func main() {
	engineURL := strings.TrimRight(envOr("VOICEVOX_ENGINE_URL", "http://127.0.0.1:50021"), "/")
	addr := ":" + envOr("PORT", "8080")
	mux := http.NewServeMux()
	mux.Handle("/tts", &handler{engineURL: engineURL, client: &http.Client{}})
	log.Printf("tts-voicevox: listening on %s (engine: %s)", addr, engineURL)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func envOr(name, defaultValue string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return defaultValue
}

// handler は POST /tts?speaker=<スタイルID>&speed=<話速> に JSON {"text": "..."} を受け、
// 24kHz・16bit・モノラルの WAV を返す。
type handler struct {
	engineURL string
	client    *http.Client
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "POST だけを受け付けます", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "text を含む JSON を送ってください", http.StatusBadRequest)
		return
	}
	// speaker の値は Engine が検証するので、ここでは確かめずに渡す。
	speaker := r.URL.Query().Get("speaker")
	if speaker == "" {
		speaker = "1"
	}
	var speed *float64
	if raw := r.URL.Query().Get("speed"); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v <= 0 {
			http.Error(w, "speed は正の数で指定してください", http.StatusBadRequest)
			return
		}
		speed = &v
	}

	query, err := h.audioQuery(r, req.Text, speaker, speed)
	if err != nil {
		log.Printf("tts-voicevox: %v", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	wav, err := h.post(r, "/synthesis", url.Values{"speaker": {speaker}}, query)
	if err != nil {
		log.Printf("tts-voicevox: %v", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	_, _ = w.Write(wav)
}

// audioQuery は合成用のクエリを作り、出力の形式と話速を書き換えて返す。
// 出力の形式は Engine の既定値（24kHz・モノラル）と同じだが、既定値が変わっても壊れないよう明示する。
func (h *handler) audioQuery(r *http.Request, text, speaker string, speed *float64) ([]byte, error) {
	body, err := h.post(r, "/audio_query", url.Values{"text": {text}, "speaker": {speaker}}, nil)
	if err != nil {
		return nil, err
	}
	var query map[string]any
	if err := json.Unmarshal(body, &query); err != nil {
		return nil, fmt.Errorf("audio_query: decode response: %w", err)
	}
	query["outputSamplingRate"] = 24000
	query["outputStereo"] = false
	if speed != nil {
		query["speedScale"] = *speed
	}
	return json.Marshal(query)
}

// post は Engine の API を呼ぶ。サーバーとの接続が切れたら、Engine への呼び出しも打ち切る。
func (h *handler) post(r *http.Request, path string, params url.Values, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, h.engineURL+path+"?"+params.Encode(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s: %s: %s", path, resp.Status, strings.TrimSpace(string(data)))
	}
	return data, nil
}
