package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestAPIErrorIsRecordedWithCauseAndSender(t *testing.T) {
	for _, code := range []string{"credit_balance_exhausted", "rate_limit_exceeded", "invalid_api_key", "server_error"} {
		t.Run(code, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(429)
				w.Write([]byte(`{"error":{"code":"` + code + `","type":"insufficient_quota","message":"API request failed"}}`))
			}))
			defer api.Close()
			s := testStage(t, &fakeAPI{}, &lightTool{})
			s.cfg.Endpoint = api.URL
			input := types.ConversationInput{Sender: "確認用AI", Record: types.ConversationRecord{Text: "調べて"}}
			s.think(context.Background(), types.BrainRequest{RequestID: "credit", Input: &input, Wake: true})
			got := records(s)
			if len(got) != 1 {
				t.Fatal(got)
			}
			record := got[0]
			if record.Recipient != "確認用AI" || record.Metadata[types.BrainRequestMetadataKey] != "credit" || record.Metadata[types.WakeMetadataKey] != true {
				t.Fatal(record)
			}
			if record.TextRecord().Text != failedText || !strings.Contains(record.TextRecord().Error, "API request failed") || !strings.Contains(record.TextRecord().Error, code) {
				t.Fatal(record)
			}
		})
	}
}

func TestImageDataInModelArgumentsAndAPIErrorsDoesNotEnterRecordsOrLogs(t *testing.T) {
	const url = "data:image/png;base64,cHJpdmF0ZQ=="
	args, _ := json.Marshal(map[string]string{"image_id": url})
	call, _ := json.Marshal(map[string]any{"id": "r", "output": []any{map[string]any{"type": "function_call", "call_id": "c", "name": "read_conversation_image", "arguments": string(args)}}})
	providerError, _ := json.Marshal(map[string]any{"error": map[string]any{"message": "invalid attachment: " + url}})
	api := &fakeAPI{replies: []string{string(call), string(providerError)}}
	s := testStage(t, api, &lightTool{})
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	s.think(t.Context(), types.BrainRequest{RequestID: "bad"})
	rows := records(s)
	if len(rows) != 2 || rows[0].TextRecord().Arguments != "" || rows[0].TextRecord().Error == "" || rows[1].TextRecord().Error == "" {
		t.Fatal("不正引数とプロバイダー失敗の記録が正しくありません")
	}
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), "cHJpdmF0ZQ") || strings.Contains(logs.String(), "cHJpdmF0ZQ") {
		t.Fatal("画像本体が記録かログに残りました")
	}
}
