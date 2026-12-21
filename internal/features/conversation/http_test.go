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

	"github.com/tetetratra/smart-speaker/internal/features/memory"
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
		if input.Record.ID == "" || input.Record.Role != types.RoleUserPost || input.Record.Source != types.TextInputSource ||
			input.Record.Sender != "" || input.Record.Recipient != "" || input.Record.External ||
			input.Record.Text != "明日の予定を\n教えて" || !input.Record.CreatedAt.Equal(receipt.AcceptedAt) ||
			!input.ModelShouldRespond || input.ModelAlreadyKnows || input.RealtimeContext {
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
		if input.Record.Role != types.RoleUserPost || input.Record.Source != "http" || len(store.Names()) != 1 || store.Names()[0] != input.Record.Sender || !input.ModelShouldRespond || input.Record.CreatedAt.IsZero() {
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

func TestHTTPHistoryIncludesSpeechAndToolDetails(t *testing.T) {
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	for _, record := range []types.ConversationRecord{
		{ID: "user", Role: types.RoleUser, Text: "買い物メモを書いて", CreatedAt: at},
		{ID: "agent", Role: types.RoleAgent, Text: "書いたよ", CreatedAt: at},
		{ID: "tool", Role: types.RoleTool, Source: "set_whiteboard", Title: "買い物", CallID: "c1", StartedAt: at, CreatedAt: at, Arguments: `{"content":"牛乳"}`, Output: `{"content":"牛乳"}`},
	} {
		var err error
		if record.ID == "agent" {
			_, err = history.AppendToConversation(types.ConversationInput{Record: record, ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, UserAlreadyKnows: true}})
		} else if record.ID == "tool" {
			_, err = history.AppendToConversation(types.ConversationInput{Record: record, ConversationFlags: types.ConversationFlags{RetainTitleOnly: true}})
		} else {
			err = history.Append(record)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	RegisterHTTP(mux, &Service{History: history})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation?since=0001-01-01T00:00:00Z", nil))
	var response struct {
		Records []map[string]any `json:"records"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || len(response.Records) != 3 {
		t.Fatal(w.Code, w.Body.String())
	}
	flags := map[string]bool{"model_already_knows": true, "model_should_respond": false, "user_already_knows": true, "subscribable": false, "realtime_context": false}
	for key, want := range flags {
		if _, exists := response.Records[0][key]; exists || response.Records[1][key] != want {
			t.Fatalf("GETで %s の未記録と値を区別できません: %s", key, w.Body.String())
		}
	}
	tool := response.Records[2]
	if tool["retain_title_only"] != true || tool["call_id"] != "c1" || tool["title"] != "買い物" || tool["arguments"] != `{"content":"牛乳"}` || tool["output"] != `{"content":"牛乳"}` || tool["started_at"] == nil {
		t.Fatal(tool)
	}
}

func TestHTTPUserInputKeepsPassiveTextAndImageOnlyDistinct(t *testing.T) {
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	var inputs []types.ConversationInput
	mux := http.NewServeMux()
	RegisterHTTP(mux, &Service{History: history, Deliver: func(_ context.Context, input types.ConversationInput) error {
		inputs = append(inputs, input)
		return nil
	}})
	for _, body := range []string{
		`{"text":"参考メモ","model_should_respond":false}`,
		`{"images":["data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNgYGAAAAAEAAH2FzhVAAAAAElFTkSuQmCC"],"model_should_respond":false}`,
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation/user", strings.NewReader(body)))
		if w.Code != http.StatusAccepted {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if len(inputs) != 2 || !inputs[0].RealtimeContext || inputs[0].ModelShouldRespond ||
		inputs[1].RealtimeContext || inputs[1].ModelShouldRespond || len(inputs[1].Record.Images) != 1 {
		t.Fatal(inputs)
	}
}

func TestHTTPHistoryCapacityUsesLastCheck(t *testing.T) {
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	capacity := memory.NewHistoryCapacity(420_000, 120_000, true)
	hook, err := memory.NewCreatorHook(memory.CreatorHookConfig{
		Memory: &memory.Store{}, OperationCreator: unusedMemoryCreator{}, HistoryCapacity: capacity,
		Deliver: func(context.Context, types.ConversationInput) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterHTTP(mux, &Service{History: history, HistoryCapacity: capacity})
	get := func() memory.HistoryCapacitySnapshot {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation?since=0001-01-01T00:00:00Z", nil))
		var response struct {
			Capacity memory.HistoryCapacitySnapshot `json:"history_capacity"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return response.Capacity
	}
	if before := get(); before.Last != nil || !before.Enabled || before.MaxBytes != 420_000 || before.RetainBytes != 120_000 {
		t.Fatalf("チェック前 = %+v", before)
	}
	hook.MemorizeOld(context.Background(), history)
	measured := get()
	if measured.Last == nil || measured.Last.Bytes != 0 || measured.Last.CheckedAt.IsZero() {
		t.Fatalf("空の過去分を計測 = %+v", measured.Last)
	}

	now := time.Now()
	for i, at := range []time.Time{now.Add(-time.Hour), now} {
		if err := history.Append(types.ConversationRecord{ID: []string{"past", "current"}[i], Role: types.RoleUser, Text: strings.Repeat("あ", 50), CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	if stale := get(); stale.Last == nil || stale.Last.Bytes != measured.Last.Bytes || !stale.Last.CheckedAt.Equal(measured.Last.CheckedAt) {
		t.Fatalf("GETで再計測されました: %+v", stale.Last)
	}
	hook.MemorizeOld(context.Background(), history)
	if updated := get(); updated.Last == nil || updated.Last.Bytes <= 0 || updated.Last.Bytes >= 300 {
		t.Fatalf("現在の会話を含まない測定 = %+v", updated.Last)
	}
}

type unusedMemoryCreator struct{}

func (unusedMemoryCreator) CreateOperations(context.Context, []types.ConversationRecord, []memory.ExistingMemory) ([]memory.Operation, error) {
	panic("上限内のチェックでは抽出しない")
}
