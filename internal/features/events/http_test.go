package events

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestExternalEventHTTP(t *testing.T) {
	for _, payload := range []string{`{"locked":false,"details":[1,"a",null]}`, `[1,"a"]`, `false`, `"home"`, `42`, `null`, `9007199254740993`, `1e309`} {
		t.Run(payload, func(t *testing.T) {
			var got types.ConversationInput
			var metadata map[string]any
			mux := http.NewServeMux()
			RegisterHTTP(mux, func(ctx context.Context, input types.ConversationInput) error {
				got = input
				metadata = types.ScheduleMetadata(ctx)
				return nil
			})
			body := `{"name":"iphone_activity","payload":` + payload + `}`
			resp := httptest.NewRecorder()
			mux.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(body)))
			if resp.Code != http.StatusAccepted {
				t.Fatalf("status=%d body=%s", resp.Code, resp.Body)
			}
			if got.Source != ExternalSource || got.Title != "iphone_activity" || got.Role != types.RoleSystem ||
				!got.External || !got.Subscribable || got.RetainTitleOnly || got.ModelShouldRespond || got.ModelAlreadyKnows || !got.UserAlreadyKnows {
				t.Fatalf("event=%#v", got)
			}
			if metadata["name"] != "iphone_activity" {
				t.Fatalf("metadata=%#v", metadata)
			}
			data, err := json.Marshal(metadata["payload"])
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != payload {
				t.Fatalf("payload=%s want=%s", data, payload)
			}
			if text := got.TextRecord().Text; !json.Valid([]byte(text)) || !strings.Contains(text, "iphone_activity") {
				t.Fatalf("text=%q", text)
			}
		})
	}
}

func TestExternalEventHTTPRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct {
		method string
		body   string
		status int
	}{
		{http.MethodGet, "", http.StatusMethodNotAllowed},
		{http.MethodPost, `{"name":"","payload":{}}`, http.StatusBadRequest},
		{http.MethodPost, `{"name":"foo"}`, http.StatusBadRequest},
		{http.MethodPost, `{"name":1,"payload":{}}`, http.StatusBadRequest},
		{http.MethodPost, `{"name":"foo","payload":`, http.StatusBadRequest},
		{http.MethodPost, `{"name":"foo","payload":{}} {}`, http.StatusBadRequest},
		{http.MethodPost, `{"name":"foo","payload":{},"model_should_respond":true}`, http.StatusBadRequest},
		{http.MethodPost, `{"name":"foo","payload":"` + strings.Repeat("x", maxEventRequestBytes) + `"}`, http.StatusRequestEntityTooLarge},
	} {
		mux := http.NewServeMux()
		RegisterHTTP(mux, func(context.Context, types.ConversationInput) error {
			t.Fatal("invalid event was delivered")
			return nil
		})
		resp := httptest.NewRecorder()
		mux.ServeHTTP(resp, httptest.NewRequest(tc.method, "/api/events", strings.NewReader(tc.body)))
		if resp.Code != tc.status {
			t.Errorf("status=%d want=%d", resp.Code, tc.status)
		}
	}
}

func TestExternalEventHTTPDeliveryError(t *testing.T) {
	mux := http.NewServeMux()
	RegisterHTTP(mux, func(context.Context, types.ConversationInput) error { return errors.New("failed") })
	resp := httptest.NewRecorder()
	mux.ServeHTTP(resp, httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(`{"name":"foo","payload":{}}`)))
	if resp.Code != http.StatusInternalServerError {
		t.Fatal(resp.Code)
	}
}
