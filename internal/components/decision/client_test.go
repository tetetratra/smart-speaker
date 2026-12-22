package decision

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecideUsesOnlyRelevantPattern(t *testing.T) {
	for _, tc := range []struct {
		turn, reply, ack, want string
		delegate               bool
	}{
		{"delegate", "hello", "operation_request", "やってみます。", true},
		{"respond", "hello", "operation_request", "こんにちは。", false},
		{"ignore", "hello", "operation_request", "", false},
	} {
		t.Run(tc.turn, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got struct {
					Questions []question
					Input     []map[string]any
				}
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(got.Questions[0].Instructions, "合成の振り分け指示") {
					t.Error("追加の振り分け指示がありません")
				}
				if len(got.Questions) != 3 || len(got.Questions[1].Choices) != 25 || len(got.Questions[2].Choices) != 25 {
					t.Errorf("選択肢が違います: %+v", got.Questions)
				}
				json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": tc.turn}, {"name": "reply", "type": "choice", "choice": tc.reply}, {"name": "ack", "type": "choice", "choice": tc.ack}}})
			}))
			defer srv.Close()
			c := Client{Endpoint: srv.URL, APIKey: "fixture", Instructions: "合成の振り分け指示", Phrases: map[string]string{"operation_request": "やってみます。"}}
			res, err := c.Decide(t.Context(), "A: 合成の文脈", "", "テスト")
			if err != nil || res.Reply != tc.want || res.Delegate != tc.delegate {
				t.Fatal(res, err)
			}
		})
	}
}
func TestLoadPhrasesGeneratesOnceAndUsesSavedValues(t *testing.T) {
	calls := 0
	out := map[string]string{}
	for _, p := range patterns {
		out[p.Value] = p.Text + "ね"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var payload map[string]any
		json.NewDecoder(r.Body).Decode(&payload)
		instructions := payload["instructions"].(string)
		for _, required := range []string{"合成の口調", "元の文をそのまま返さず", "元の意味", "完了したとは言わない"} {
			if !strings.Contains(instructions, required) {
				t.Errorf("口調変換の指示に %q がありません", required)
			}
		}
		raw, _ := json.Marshal(out)
		json.NewEncoder(w).Encode(map[string]any{"status": "completed", "output": []map[string]any{{"content": []map[string]string{{"type": "output_text", "text": string(raw)}}}}})
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "phrases.json")
	for i := 0; i < 2; i++ {
		got, err := LoadPhrases(context.Background(), path, "合成の口調", "fixture", "fixture", srv.URL, nil)
		if err != nil || got["hello"] != out["hello"] {
			t.Fatal(got, err)
		}
	}
	if calls != 1 {
		t.Fatal("再起動時に生成が走った", calls)
	}
}
