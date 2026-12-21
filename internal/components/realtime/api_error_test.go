package realtime

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestDialPreservesAPIErrorFromHandshake(t *testing.T) {
	for _, status := range []int{401, 429, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				fmt.Fprint(w, `{"error":{"message":"Original API error"}}`)
			}))
			defer api.Close()
			_, err := dial(context.Background(), Config{APIKey: "local", Endpoint: api.URL}, 1)
			if err == nil || !strings.Contains(err.Error(), "Original API error") {
				t.Fatal(err)
			}
		})
	}
}

func TestAPIErrorEventsAreRecorded(t *testing.T) {
	for _, eventType := range []string{"error", "response.done"} {
		for _, code := range []string{"credit_balance_exhausted", "rate_limit_exceeded", "server_error"} {
			t.Run(eventType+"/"+code, func(t *testing.T) {
				s := newTestStage(t)
				epoch := s.epoch
				detail := map[string]any{"code": code, "message": "Original API error"}
				event := map[string]any{"type": "error", "error": detail}
				if eventType == "response.done" {
					request, _ := startVoice(t, s, "user")
					metadata := request["metadata"]
					serverEventForTest(s, voiceWireEvent("response.created", "voice", "in_progress", metadata))
					event = voiceWireEvent("response.done", "voice", "failed", metadata)
					event["response"].(map[string]any)["status_details"] = map[string]any{"error": detail}
				} else {
					s.transport = nil
				}
				serverEventForTest(s, event)
				if eventType == "error" {
					status := (<-s.session.Downstream).(types.EventRealtimeStatus)
					if status.Status != "error" {
						t.Fatal(status)
					}
				} else if s.epoch != epoch {
					t.Fatal("応答の個別失敗で接続を破棄しました", s.epoch)
				}
				input := (<-s.response.Downstream).(types.EventConversationInput)
				if !strings.Contains(input.ConversationInput.TextRecord().Error, "Original API error") || !strings.Contains(input.ConversationInput.TextRecord().Error, code) || input.UserAlreadyKnows {
					t.Fatal(input)
				}
			})
		}
	}
}

func TestNormalMicrophoneDisconnectDoesNotRecordAPIError(t *testing.T) {
	s := newTestStage(t)
	s.transport = nil
	s.peers = map[string]bool{"phone": true}
	s.handle(context.Background(), types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{PeerID: "phone", Connected: false}})
	select {
	case e := <-s.response.Downstream:
		t.Fatal("通常切断をAPIエラーとして記録しました", e)
	default:
	}
}
