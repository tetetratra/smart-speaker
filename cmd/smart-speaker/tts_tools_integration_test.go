package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/tts"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// 外部の音声合成だけをローカルHTTPへ置き換え、本体のツール登録・実行・音声生成・画面用APIを通す。
func TestTTSToolsSwitchSynthesisAndShareHTTPSelection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	calls := make(chan string, 8)
	adapter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Text != "切り替えの確認" || r.Method != http.MethodPost {
			t.Error("音声合成リクエストが不正です", err)
		}
		calls <- r.URL.Path
		// 24kHz・16bit・モノラルのPCMを含む最小のWAV。
		wav := make([]byte, 46)
		copy(wav, "RIFF")
		binary.LittleEndian.PutUint32(wav[4:], 38)
		copy(wav[8:], "WAVEfmt ")
		binary.LittleEndian.PutUint32(wav[16:], 16)
		binary.LittleEndian.PutUint16(wav[20:], 1)
		binary.LittleEndian.PutUint16(wav[22:], 1)
		binary.LittleEndian.PutUint32(wav[24:], 24000)
		binary.LittleEndian.PutUint32(wav[28:], 48000)
		binary.LittleEndian.PutUint16(wav[32:], 2)
		binary.LittleEndian.PutUint16(wav[34:], 16)
		copy(wav[36:], "data")
		binary.LittleEndian.PutUint32(wav[40:], 2)
		wav[44] = 1
		_, _ = w.Write(wav)
	}))
	defer adapter.Close()
	selector, err := tts.NewSelector(tts.Config{Providers: []tts.ProviderConfig{
		{ID: "voicevox", Label: "VOICEVOX", URL: adapter.URL + "/voicevox"},
		{ID: "elevenlabs", Label: "ElevenLabs", URL: adapter.URL + "/elevenlabs"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	reg := buildToolRegistry(nil, runtimeServices{TTS: selector})
	for _, name := range []string{"get_tts", "set_tts"} {
		found := false
		for _, def := range reg.Definitions() {
			if def.(map[string]any)["name"] == name {
				found = true
			}
		}
		if !found || reg.AIHandlers()[name] == nil {
			t.Fatalf("%sがAI向けに登録されていません", name)
		}
		if buildToolRegistry(nil, runtimeServices{}).Handlers()[name] != nil {
			t.Fatalf("TTS未設定時に%sが登録されました", name)
		}
	}
	executor := execution.NewDynamic(reg.AIHandlers)
	run := func(name, args string) map[string]json.RawMessage {
		t.Helper()
		result := executor.Execute(ctx, types.ToolRequest{Name: name, Arguments: json.RawMessage(args)})
		var out map[string]json.RawMessage
		if err := json.Unmarshal(result.Output, &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	initial := run("get_tts", `{}`)
	var options []tts.ProviderOption
	if err := json.Unmarshal(initial["providers"], &options); err != nil || len(options) != 2 || options[1].Label != "ElevenLabs" || string(initial["provider"]) != `"voicevox"` {
		t.Fatalf("一覧・現在値が不正です: %s", initial)
	}
	stage, err := tts.NewStage(selector)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); stage.Run(ctx) }()
	defer func() { cancel(); <-done; _ = stage.Close() }()
	mux := http.NewServeMux()
	registerTTSAPI(mux, selector)
	for _, provider := range []string{"elevenlabs", "voicevox"} {
		out := run("set_tts", `{"provider":"`+provider+`"}`)
		if out["error"] != nil || string(out["provider"]) != `"`+provider+`"` {
			t.Fatalf("切り替えに失敗しました: %s", out)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/tts", nil))
		var selection tts.Selection
		if err := json.Unmarshal(rec.Body.Bytes(), &selection); err != nil || selection.Provider != provider {
			t.Fatal("画面用APIに選択が共有されません", err)
		}
		select {
		case stage.Upstream <- types.EventTimelineItem{TimelineItem: types.TimelineItem{Kind: types.TimelineKindSpeech, Text: "切り替えの確認"}}:
		case <-ctx.Done():
			t.Fatal("音声生成を開始できません")
		}
		select {
		case evt := <-stage.Downstream:
			speech, ok := evt.(types.EventPlayableSpeech)
			if !ok || speech.PlayableSpeech.Audio != base64.StdEncoding.EncodeToString([]byte{1, 0}) {
				t.Fatalf("再生用音声が不正です: %#v", evt)
			}
		case <-ctx.Done():
			t.Fatal("音声が生成されません")
		}
		if got := <-calls; got != "/"+provider {
			t.Fatalf("合成先 = %s, 期待値 = %s", got, provider)
		}
	}
	if out := run("set_tts", `{"provider":"unknown"}`); out["error"] == nil || selector.Snapshot().Provider != "voicevox" {
		t.Fatalf("未知のTTSで選択が変わりました: %s", out)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/tts", strings.NewReader(`{"provider":"elevenlabs"}`)))
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	if out := run("get_tts", `{}`); string(out["provider"]) != `"elevenlabs"` {
		t.Fatal("画面からの変更をツールで取得できません")
	}
}
