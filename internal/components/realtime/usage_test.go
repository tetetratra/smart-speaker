package realtime

import (
	"encoding/json"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestASRUsageRecordedForCompletedAudio(t *testing.T) {
	s := newTestStage(t)
	u, err := aiusage.Open(t.Context(), filepath.Join(t.TempDir(), "usage.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	s.cfg.Usage = u
	u.Activate("voice", "origin")
	serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "u", "transcript": "test", "usage": map[string]any{"type": "duration", "seconds": 3}})
	mux := http.NewServeMux()
	aiusage.RegisterHTTP(mux, u)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/ai-usage", nil))
		var report aiusage.Report
		if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		for _, row := range report.Rows {
			if sum := row.AI[aiusage.Transcription]; sum != nil && sum.Calls == 1 && sum.UnknownCost == 0 {
				if sum.Cost < 0.000224 || sum.Cost > 0.000226 || sum.UnknownCost != 0 || sum.Duration == nil || sum.Duration.Seconds != 3 {
					t.Fatalf("unexpected usage: %+v", sum)
				}
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("文字起こしの使用量を記録していません")
}
