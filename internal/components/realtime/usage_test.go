package realtime

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
)

func TestReportedUsagePricesMiniInActualRealtimeEventPath(t *testing.T) {
	for name, endpoint := range map[string]string{"global": "", "external": "wss://example.invalid/realtime"} {
		t.Run(name, func(t *testing.T) {
			usage, err := aiusage.Open(t.Context(), filepath.Join(t.TempDir(), "usage.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			s := newTestStage(t)
			s.cfg.Usage, s.cfg.Endpoint, s.cfg.Model = usage, endpoint, "gpt-realtime-2.1"
			usage.Activate("voice", "fixture-input")
			usage.Start(aiusage.Call{ID: "fixture-voice", Origin: "fixture-input", AI: aiusage.Realtime, Model: s.cfg.Model, Status: "pending"})
			s.serverEvent(t.Context(), []byte(`
			{
			  "type": "response.done",
			  "response": {
			    "id": "fixture-response",
			    "status": "completed",
			    "model": "gpt-realtime-2.1-mini",
			    "metadata": {
			      "voice_request": "fixture-voice"
			    },
			    "output": [
			      {
			        "type": "function_call",
			        "name": "return_voice_turn",
			        "arguments": "{\"transcript\":\"合成入力\",\"reply\":\"応答\",\"delegate_to_brain\":false}"
			      }
			    ],
			    "usage": {
			      "input_tokens": 1260,
			      "output_tokens": 85,
			      "input_token_details": {
			        "text_tokens": 1000,
			        "audio_tokens": 260,
			        "cached_tokens": 860,
			        "cached_tokens_details": {
			          "text_tokens": 860
			        }
			      },
			      "output_token_details": {
			        "text_tokens": 85
			      }
			    }
			  }
			}
			`))

			mux := http.NewServeMux()
			aiusage.RegisterHTTP(mux, usage)
			for until := time.Now().Add(2 * time.Second); time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/ai-usage", nil))
				var report aiusage.Report
				if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
					t.Fatal(err)
				}
				for _, row := range report.Rows {
					rt := row.AI[aiusage.Realtime]
					if rt == nil || rt.Input.Value == 0 {
						continue
					}
					if rt.Calls != 1 || len(rt.Models) != 1 || rt.Models[0] != "gpt-realtime-2.1-mini" {
						t.Fatalf("APIから返ったモデルIDと一致しない: %+v", rt)
					}
					want := (140*.60 + 860*.06 + 260*10 + 85*2.40) / 1e6
					if endpoint == "" && (rt.UnknownCost != 0 || math.Abs(rt.Cost-want) > 1e-10) ||
						endpoint != "" && (rt.UnknownCost != 1 || rt.Cost != 0) {
						t.Fatalf("公式接続と外部を区別した推定になっていない: %+v", rt)
					}
					return
				}
			}
			t.Fatal("応答の使用量が集計に届かなかった")
		})
	}
}
