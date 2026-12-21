package claudecode

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/plugins/claudecode/agentbridge"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestAgentEventsAPI(t *testing.T) {
	var delivered []types.ConversationInput
	service := agentbridge.NewService(agentbridge.NewClient("http://bridge.invalid", "token"), func(_ context.Context, p types.ConversationInput) error {
		delivered = append(delivered, p)
		return nil
	})
	mux := http.NewServeMux()
	registerAgentEventsAPI(mux, service, "secret-token")
	post := func(token, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/agent-events", strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	body := `{"agent":"claude","type":"completed","event_id":"e1","task_id":"t1","session_id":"s1","request":"読んで","summary":"読みました","details":[]}`
	if code := post("", body); code != http.StatusUnauthorized {
		t.Fatal(code)
	}
	if code := post("wrong", body); code != http.StatusUnauthorized {
		t.Fatal(code)
	}
	if code := post("secret-token", "{"); code != http.StatusBadRequest {
		t.Fatal(code)
	}
	if code := post("secret-token", `{"agent":"claude","type":"other","event_id":"e","task_id":"t","session_id":"s"}`); code != http.StatusBadRequest {
		t.Fatal(code)
	}
	for range 2 {
		if code := post("secret-token", body); code != http.StatusAccepted {
			t.Fatal(code)
		}
	}
	if len(delivered) != 1 {
		t.Fatal(delivered)
	}
	for _, invalid := range []string{
		strings.Replace(body, `"agent":"claude",`, "", 1),
		strings.Replace(body, `"agent":"claude"`, `"agent":null`, 1),
		strings.Replace(body, `"agent":"claude"`, `"agent":""`, 1),
	} {
		if code := post("secret-token", invalid); code != http.StatusBadRequest {
			t.Fatalf("agentの指定がない通知を受け付けました: %d", code)
		}
	}

	disabled := http.NewServeMux()
	registerAgentEventsAPI(disabled, nil, "")
	rec := httptest.NewRecorder()
	disabled.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/agent-events", strings.NewReader(body)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatal(rec.Code)
	}
}

func TestAgentEventsIngressFailureIsRetryable(t *testing.T) {
	calls := 0
	service := agentbridge.NewService(nil, func(context.Context, types.ConversationInput) error {
		calls++
		if calls == 1 {
			return errors.New("一時的な受付失敗")
		}
		return nil
	})
	mux := http.NewServeMux()
	registerAgentEventsAPI(mux, service, "token")
	for _, want := range []int{http.StatusServiceUnavailable, http.StatusAccepted} {
		req := httptest.NewRequest(http.MethodPost, "/api/agent-events", strings.NewReader(`{"agent":"claude","type":"completed","event_id":"e","task_id":"t","session_id":"s"}`))
		req.Header.Set("Authorization", "Bearer token")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
}

func TestAgentEventsRouteToSelectedAgent(t *testing.T) {
	var delivered []types.ConversationInput
	accept := func(_ context.Context, input types.ConversationInput) error {
		delivered = append(delivered, input)
		return nil
	}
	claude := agentbridge.NewService(agentbridge.NewClient("http://bridge.test", "token"), accept)
	codex := agentbridge.NewService(agentbridge.NewClient("http://bridge.test/codex", "token", agentbridge.Codex), accept)
	for _, test := range []struct {
		name, agent   string
		claude, codex *agentbridge.Service
		want          int
		source        string
	}{
		{"空文字は拒否", "", claude, codex, 400, ""},
		{"明示Claude", "claude", claude, codex, 202, "claude_code"},
		{"Codex", "codex", claude, codex, 202, "codex"},
		{"Codexのみ", "codex", nil, codex, 202, "codex"},
		{"Claude無効", "claude", nil, codex, 503, ""},
		{"Codex無効", "codex", claude, nil, 503, ""},
		{"未知", "other", claude, codex, 400, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			mux := http.NewServeMux()
			registerAgentEventsAPI(mux, test.claude, "token", test.codex)
			body := fmt.Sprintf(`{"agent":%q,"type":"completed","event_id":%q,"task_id":"t","session_id":"s","summary":"Claude Codeという元の結果"}`, test.agent, test.name)
			req := httptest.NewRequest(http.MethodPost, "/api/agent-events", strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer token")
			rec := httptest.NewRecorder()
			before := len(delivered)
			mux.ServeHTTP(rec, req)
			if rec.Code != test.want {
				t.Fatal(rec.Code, rec.Body.String())
			}
			if test.want == 202 {
				if len(delivered) != before+1 {
					t.Fatal(delivered)
				}
				record := delivered[len(delivered)-1]
				if record.Source != test.source || !strings.Contains(record.TextRecord().Text, "Claude Codeという元の結果") {
					t.Fatal(record)
				}
			} else if len(delivered) != before {
				t.Fatal("無効な通知を受け付けました")
			}
		})
	}
}
