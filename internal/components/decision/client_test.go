package decision

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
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
		{"respond", "short_yes", "delegate_wait", "うん。", false},
		{"delegate", "short_yes", "delegate_wait", "ちょっと待ってね。", true},
		{"ignore", "short_yes", "delegate_wait", "", false},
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
				if len(got.Questions) != 3 || len(got.Questions[1].Choices) != 40 || len(got.Questions[2].Choices) != 40 {
					t.Errorf("選択肢が違います: %+v", got.Questions)
				}
				json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": tc.turn}, {"name": "reply", "type": "choice", "choice": tc.reply}, {"name": "ack", "type": "choice", "choice": tc.ack}}})
			}))
			defer srv.Close()
			c := Client{Endpoint: srv.URL, APIKey: "fixture", Instructions: "合成の振り分け指示", Phrases: map[string][]string{"operation_request": {"やってみます。", "試してみるよ。", "任せてね。"}}}
			seen := map[string]bool{}
			n := 1
			if tc.delegate && tc.ack == "operation_request" {
				n = 64
			}
			for i := 0; i < n; i++ {
				res, err := c.Decide(t.Context(), "A: 合成の文脈", "", "テスト")
				if err != nil || res.Delegate != tc.delegate {
					t.Fatal(res, err)
				}
				if tc.delegate && tc.ack == "operation_request" {
					if res.Reply != "やってみます。" && res.Reply != "試してみるよ。" && res.Reply != "任せてね。" {
						t.Fatal("選択されたIDの候補ではない", res.Reply)
					}
					seen[res.Reply] = true
				} else if res.Reply != tc.want {
					t.Fatal(res.Reply)
				}
			}
			if tc.delegate && tc.ack == "operation_request" && len(seen) < 2 {
				t.Fatal("候補がランダムに選択されていない")
			}
		})
	}
}
func TestLoadPhrasesGeneratesOnceAndUsesSavedValues(t *testing.T) {
	calls := 0
	out := map[string][]string{}
	for _, p := range patterns {
		out[p.Value] = []string{p.Text + "1", p.Text + "2", p.Text + "3"}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var payload map[string]any
		json.NewDecoder(r.Body).Decode(&payload)
		instructions := payload["instructions"].(string)
		for _, required := range []string{"合成の口調", "元の文と同程度かそれより短い", "元の意味", "完了したとは言わない"} {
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
		if err != nil || !reflect.DeepEqual(got["hello"], out["hello"]) {
			t.Fatal(got, err)
		}
	}
	if calls != 1 {
		t.Fatal("再起動時に生成が走った", calls)
	}
}

func TestDecodePhrasesRejectsInvalidVariants(t *testing.T) {
	for _, texts := range [][]string{{"ひとつ"}, {"一", "二", "三", "四"}, {"一", " 一 ", "三"}, {"一", " ", "三"}} {
		data := map[string][]string{}
		for _, p := range patterns {
			data[p.Value] = []string{"一", "二", "三"}
		}
		data["hello"] = texts
		raw, _ := json.Marshal(data)
		if _, err := decodePhrases(raw); err == nil {
			t.Fatalf("不正な候補を受理した: %v", texts)
		}
	}
}

func TestPatternsHaveFortyUniqueChoicesPerRoute(t *testing.T) {
	if ackCount != 40 || len(patterns)-ackCount != 40 {
		t.Fatalf("定型選択肢の数が不正です: %d, %d", len(patterns)-ackCount, ackCount)
	}
	seen := map[string]bool{}
	for _, p := range patterns {
		if seen[p.Value] || p.Text == "" {
			t.Fatalf("重複または空の定型文: %s", p.Value)
		}
		seen[p.Value] = true
	}
}

func TestDecideValidatesOnlyUsedAnswers(t *testing.T) {
	for _, tc := range []struct {
		name, turn, replyType, ackType, want string
		delegate, wantErr                    bool
	}{
		{"unused reply refusal", "delegate", "refusal", "choice", "ちょっと待ってね。", true, false},
		{"unused ack refusal", "respond", "choice", "refusal", "うん。", false, false},
		{"both unused refusals", "ignore", "refusal", "refusal", "", false, false},
		{"selected ack refusal", "delegate", "choice", "refusal", "", true, true},
		{"selected reply refusal", "respond", "refusal", "choice", "", false, true},
		{"missing selected answer", "respond", "", "choice", "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				answers := []map[string]string{{"type": "choice", "name": "turn", "choice": tc.turn}}
				if tc.replyType != "" {
					a := map[string]string{"type": tc.replyType, "name": "reply"}
					if tc.replyType == "choice" {
						a["choice"] = "short_yes"
					}
					answers = append(answers, a)
				}
				if tc.ackType != "" {
					a := map[string]string{"type": tc.ackType, "name": "ack"}
					if tc.ackType == "choice" {
						a["choice"] = "delegate_wait"
					}
					answers = append(answers, a)
				}
				json.NewEncoder(w).Encode(map[string]any{"answers": answers})
			}))
			defer srv.Close()
			c := Client{Endpoint: srv.URL, APIKey: "fixture"}
			got, err := c.Decide(t.Context(), "", "", "合成の発話")
			if (err != nil) != tc.wantErr || got.Reply != tc.want || got.Delegate != tc.delegate {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
}
