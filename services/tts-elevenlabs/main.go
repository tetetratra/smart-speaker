// tts-elevenlabs は、smart-speaker の音声合成のプロトコルを ElevenLabs の API に変換するアダプタ。
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
)

const (
	sampleRate     = 24000
	bitsPerSample  = 16
	channels       = 1
	defaultModel   = "eleven_v3"
	defaultAPIBase = "https://api.elevenlabs.io"
)

// voiceSettings は ElevenLabs の voice_settings。以前サーバーに組み込んでいたときと同じ固定値。
var voiceSettings = map[string]any{
	"stability":         1.0,
	"similarity_boost":  0.8,
	"speed":             1.2,
	"use_speaker_boost": true,
}

func main() {
	addr := ":" + envOr("PORT", "8080")
	apiKey := strings.TrimSpace(os.Getenv("ELEVENLABS_API_KEY"))
	if apiKey == "" {
		// ElevenLabs を使わない環境でも compose で起動するので、起動は止めずにリクエストのときにエラーを返す。
		log.Print("tts-elevenlabs: ELEVENLABS_API_KEY is not set; requests will fail")
	}
	mux := http.NewServeMux()
	mux.Handle("/tts", &handler{apiBase: defaultAPIBase, apiKey: apiKey, client: &http.Client{}})
	log.Printf("tts-elevenlabs: listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func envOr(name, defaultValue string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return defaultValue
}

// handler は POST /tts?voice_id=<voice ID>&model=<モデル> に JSON {"text": "..."} を受け、
// 24kHz・16bit・モノラルの WAV を返す。
type handler struct {
	apiBase string
	apiKey  string
	client  *http.Client
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "POST だけを受け付けます", http.StatusMethodNotAllowed)
		return
	}
	if h.apiKey == "" {
		http.Error(w, "ELEVENLABS_API_KEY が設定されていません", http.StatusInternalServerError)
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "text を含む JSON を送ってください", http.StatusBadRequest)
		return
	}
	voiceID := r.URL.Query().Get("voice_id")
	if voiceID == "" {
		http.Error(w, "voice_id を URL のクエリで指定してください", http.StatusBadRequest)
		return
	}
	// 選択肢
	// eleven_multilingual_v2: 漢字で読めないことが多い
	// eleven_flash_v2_5: 未検証。数字や日付の読み上げが難点らしい。リアルタイム向け
	// eleven_turbo_v2_5: 40,000 文字/リクエスト の上限あり
	// eleven_v3: 高品質だがレイテンシは高め
	model := r.URL.Query().Get("model")
	if model == "" {
		model = defaultModel
	}

	pcm, err := h.synthesize(r, voiceID, model, req.Text)
	if err != nil {
		log.Printf("tts-elevenlabs: %v", err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	_, _ = w.Write(wavFromPCM(pcm))
}

// synthesize は ElevenLabs で読み上げ、生の PCM（24kHz・16bit・モノラル）を返す。
// ElevenLabs の出力形式に WAV は無いので、pcm_24000 で受け取ってから WAV にする。
func (h *handler) synthesize(r *http.Request, voiceID, model, text string) ([]byte, error) {
	body, err := json.Marshal(map[string]any{
		"text":                     text,
		"model_id":                 model,
		"language_code":            "ja",
		"apply_text_normalization": "on",
		"voice_settings":           voiceSettings,
	})
	if err != nil {
		return nil, err
	}
	endpoint := fmt.Sprintf("%s/v1/text-to-speech/%s/stream?output_format=pcm_24000", h.apiBase, url.PathEscape(voiceID))
	// サーバーとの接続が切れたら、ElevenLabs への呼び出しも打ち切る。
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("xi-api-key", h.apiKey)
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("elevenlabs: %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	return data, nil
}

// wavFromPCM は、生の PCM に WAV のヘッダ（RIFF・fmt・data）を付ける。
func wavFromPCM(pcm []byte) []byte {
	const blockAlign = channels * bitsPerSample / 8
	var out bytes.Buffer
	out.WriteString("RIFF")
	_ = binary.Write(&out, binary.LittleEndian, uint32(36+len(pcm)))
	out.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(channels), uint32(sampleRate), uint32(sampleRate * blockAlign), uint16(blockAlign), uint16(bitsPerSample)} {
		_ = binary.Write(&out, binary.LittleEndian, v)
	}
	out.WriteString("data")
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(pcm)))
	out.Write(pcm)
	return out.Bytes()
}
