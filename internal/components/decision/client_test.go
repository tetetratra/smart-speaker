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

func TestDecideSelectsCombinedChoice(t *testing.T) {
	for _, tc := range []struct {
		choice, want string
		delegate     bool
	}{
		{"delegate__operation_request", "やってみます。", true},
		{"respond__hello", "こんにちは。", false},
		{"ignore", "", false},
		{"respond__short_yes", "うん。", false},
		{"delegate__wait", "ちょっと待ってね。", true},
		{"respond__hear_clear", "うん、聞こえてるよ。", false},
		{"delegate__volume_up", "音量を上げるね。", true},
		{"delegate__discussion", "一緒に考えてみよう。", true},
	} {
		t.Run(tc.choice, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got struct {
					Questions []question
					Input     []map[string]any
				}
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
					http.Error(w, "invalid input", 400)
					return
				}
				if len(got.Questions) != 1 || len(got.Questions[0].Choices) != 151 || got.Questions[0].Name != "turn" {
					t.Errorf("選択肢が違います: %+v", got.Questions)
				} else if !strings.Contains(got.Questions[0].Instructions, "合成の振り分け指示") {
					t.Error("追加の振り分け指示がありません")
				}
				json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": tc.choice}}})
			}))
			defer srv.Close()
			c := Client{Endpoint: srv.URL, APIKey: "fixture", Instructions: "合成の振り分け指示", Phrases: map[string][]string{"operation_request": {"やってみます。", "試してみるよ。", "任せてね。"}}}
			seen := map[string]bool{}
			n := 1
			if tc.choice == "delegate__operation_request" {
				n = 64
			}
			for i := 0; i < n; i++ {
				res, err := c.Decide(t.Context(), "A: 合成の文脈", "", "テスト")
				if err != nil || res.Delegate != tc.delegate {
					t.Fatal(res, err)
				}
				if n > 1 {
					if res.Reply != "やってみます。" && res.Reply != "試してみるよ。" && res.Reply != "任せてね。" {
						t.Fatal("選択されたIDの候補ではない", res.Reply)
					}
					seen[res.Reply] = true
				} else if res.Reply != tc.want {
					t.Fatal(res.Reply)
				}
			}
			if n > 1 && len(seen) < 2 {
				t.Fatal("候補がランダムに選択されていない")
			}
		})
	}
}

func TestAllCombinedChoicesUseOriginalPhraseIDs(t *testing.T) {
	cs := choices()
	if len(cs) != 151 || cs[0].Value != "ignore" {
		t.Fatal("選択肢の数が不正です")
	}
	seen := map[string]bool{"ignore": true}
	for i, p := range patterns {
		c := cs[i+1]
		delegate := i >= len(patterns)-ackCount
		wantPrefix := "respond__"
		if delegate {
			wantPrefix = "delegate__"
		}
		if seen[c.Value] || !strings.HasPrefix(c.Value, wantPrefix) {
			t.Fatal("不正な選択肢", c)
		}
		seen[c.Value] = true
		t.Run(c.Value, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": c.Value}}})
			}))
			defer srv.Close()
			client := Client{Endpoint: srv.URL, APIKey: "fixture", Phrases: map[string][]string{p.Value: {"保存済みの文"}}}
			got, err := client.Decide(t.Context(), "", "", "合成の発話")
			if err != nil || got.Delegate != delegate || got.Reply != "保存済みの文" {
				t.Fatalf("got=%+v err=%v", got, err)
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

func TestPatternsHaveFiftyAndHundredUniqueChoicesPerRoute(t *testing.T) {
	if ackCount != 100 || len(patterns)-ackCount != 50 {
		t.Fatalf("定型選択肢の数が不正です: %d, %d", len(patterns)-ackCount, ackCount)
	}
	seen := map[string]bool{}
	texts := map[bool]map[string]bool{false: {}, true: {}}
	for i, p := range patterns {
		delegate := i >= len(patterns)-ackCount
		if seen[p.Value] || p.Text == "" || texts[delegate][p.Text] {
			t.Fatalf("重複または空の定型文: %s", p.Value)
		}
		seen[p.Value] = true
		texts[delegate][p.Text] = true
	}
}

func TestDecideRejectsInvalidSingleAnswer(t *testing.T) {
	for name, body := range map[string]string{
		"refusal":        `{"answers":[{"name":"turn","type":"refusal"}]}`,
		"missing":        `{"answers":[]}`,
		"unknown choice": `{"answers":[{"name":"turn","type":"choice","choice":"delegate__unknown"}]}`,
		"wrong name":     `{"answers":[{"name":"reply","type":"choice","choice":"respond__hello"}]}`,
		"multiple":       `{"answers":[{"name":"turn","type":"choice","choice":"ignore"},{"name":"turn","type":"choice","choice":"delegate__wait"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
			defer srv.Close()
			c := Client{Endpoint: srv.URL, APIKey: "fixture"}
			got, err := c.Decide(t.Context(), "", "", "合成の発話")
			if err == nil || got.Reply != "" || got.Delegate {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
}
