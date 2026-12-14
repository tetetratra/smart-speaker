package conversation

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/participants"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestHTTPUserInputRequestsSpokenReplyWithoutRegisteringParticipant(t *testing.T) {
	var inputs []types.ConversationInput
	// 外部の会話相手を登録するStoreがなくても、本人の入力は受け付けられる。
	service := &Service{Deliver: func(_ context.Context, input types.ConversationInput) error {
		inputs = append(inputs, input)
		return nil
	}}
	mux := http.NewServeMux()
	RegisterHTTP(mux, service)
	for _, body := range []string{`{}`, `{"text":" "}`, `{"text":123}`, `null`, `{"text":"依頼"} {}`, `{"text":"依頼"}x`} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation/user", strings.NewReader(body)))
		if w.Code != http.StatusBadRequest || len(inputs) != 0 {
			t.Fatal(body, w.Code, inputs)
		}
	}
	for range 2 {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation/user", strings.NewReader(`{"text":"  明日の予定を\n教えて  "}`)))
		var receipt struct {
			AcceptedAt time.Time `json:"accepted_at"`
		}
		if w.Code != http.StatusAccepted || json.Unmarshal(w.Body.Bytes(), &receipt) != nil || receipt.AcceptedAt.IsZero() {
			t.Fatal(w.Code, w.Body.String())
		}
		input := inputs[len(inputs)-1]
		if input.Record.ID == "" || input.Record.Role != types.RoleUser || input.Record.Source != types.TextInputSource ||
			input.Record.Sender != "" || input.Record.Recipient != "" || input.Record.External ||
			input.Record.Text != "明日の予定を\n教えて" || !input.Record.CreatedAt.Equal(receipt.AcceptedAt) ||
			!input.ModelShouldRespond || input.ModelAlreadyKnows {
			t.Fatal(input)
		}
	}
	if inputs[0].Record.ID == inputs[1].Record.ID {
		t.Fatal("別々の送信が同じ記録IDになりました")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation/user", nil))
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
		t.Fatal(w.Code, w.Header())
	}
	service.Deliver = func(context.Context, types.ConversationInput) error { return errors.New("受付失敗") }
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation/user", strings.NewReader(`{"text":"依頼"}`)))
	if w.Code != http.StatusInternalServerError {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestHTTPValidationAndRegistrationBeforeDelivery(t *testing.T) {
	store, err := participants.NewStore(filepath.Join(t.TempDir(), "participants.json"))
	if err != nil {
		t.Fatal(err)
	}
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	deliveries := 0
	service := &Service{Participants: store, History: history, Deliver: func(_ context.Context, input types.ConversationInput) error {
		deliveries++
		if len(store.Names()) != 1 || store.Names()[0] != input.Record.Sender || !input.ModelShouldRespond || input.Record.CreatedAt.IsZero() {
			t.Fatal(input, store.Names())
		}
		return nil
	}}
	mux := http.NewServeMux()
	RegisterHTTP(mux, service)
	guideResponse := httptest.NewRecorder()
	mux.ServeHTTP(guideResponse, httptest.NewRequest("GET", "/api/conversation/guide", nil))
	for _, content := range []string{"私はスマートスピーカーです", "詳しい機能や使える連携を知りたい場合は、私に聞いてください", "https://github.com/tetetratra/smart-speaker", "POST /api/conversation", "GET /api/conversation?since=", "長時間放置"} {
		if !strings.Contains(guideResponse.Body.String(), content) {
			t.Fatalf("ガイドに必要な案内がありません: %s", content)
		}
	}
	if guideResponse.Code != 200 || strings.Contains(guideResponse.Body.String(), "頭脳AI") || strings.Contains(guideResponse.Body.String(), "会話AI") {
		t.Fatal(guideResponse.Code, guideResponse.Body.String())
	}
	for _, body := range []string{`{}`, `{"text":"依頼"}`, `{"sender":"相手"}`, `{"sender":" ","text":"依頼"}`, `{"sender":1,"text":"依頼"}`, `{} {}`} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatal(body, w.Code)
		}
	}
	if deliveries != 0 || len(store.Names()) != 0 {
		t.Fatal("不正な入力で会話相手を登録しました")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation", strings.NewReader(`{"sender":"相手","text":"依頼"}`)))
	var receipt map[string]string
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &receipt) != nil || receipt["accepted_at"] == "" || deliveries != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, path := range []string{"/api/conversation", "/api/conversation?since=invalid"} {
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 400 {
			t.Fatal(path, w.Code)
		}
	}
}
