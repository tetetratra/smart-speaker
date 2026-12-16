package brain

import (
	"context"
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
			input := types.ConversationRecord{Sender: "確認用AI", Text: "調べて"}
			s.think(context.Background(), types.BrainRequest{RequestID: "credit", Input: &input, Wake: true})
			got := records(s)
			if len(got) != 1 {
				t.Fatal(got)
			}
			record := got[0].Record
			if record.Recipient != "確認用AI" || record.Metadata[types.BrainRequestMetadataKey] != "credit" || record.Metadata[types.WakeMetadataKey] != true {
				t.Fatal(record)
			}
			if record.Text != failedText || !strings.Contains(record.Error, "API request failed") || !strings.Contains(record.Error, code) {
				t.Fatal(record)
			}
		})
	}
}
