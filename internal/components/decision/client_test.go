package decision

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestDecideSelectsRouteThenPhrase(t *testing.T) {
	for _, tc := range []struct {
		route, phrase, want string
		tier                types.BrainTier
	}{
		{"low", "delegate__operation_request", "やってみるね。", types.BrainTierLow},
		{"medium", "delegate__check_request", "確認してみるね。", types.BrainTierMedium},
		{"high", "delegate__wait", "ちょっと待ってね。", types.BrainTierHigh},
		{"respond", "respond__hear_clear", "うん、聞こえてるよ。", ""},
		{"low", "delegate__volume_up", "音量を上げるね。", types.BrainTierLow},
		{"high", "delegate__discussion", "一緒に考えてみよう。", types.BrainTierHigh},
		{"respond", "respond__hello", "こんにちは。", ""},
		{"ignore", "", "", ""},
	} {
		t.Run(tc.route, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got struct {
					Questions []question
					Input     []map[string]any
				}
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
					return
				}
				calls++
				q := got.Questions[0]
				selected := tc.route
				if calls == 1 {
					if len(q.Choices) != 5 || !strings.Contains(q.Instructions, "合成の振り分け指示") {
						t.Errorf("振り分け不正: %+v", q)
					}
				} else {
					selected = tc.phrase
					expected := len(patterns) - ackCount
					prefix := "respond__"
					if tc.tier != "" {
						expected = ackCount
						prefix = "delegate__"
					}
					if !strings.Contains(q.Instructions, "合成の振り分け指示") {
						t.Error("一次応答の指示に追加指示がない")
					}
					if len(q.Choices) != expected {
						t.Errorf("候補数不正: %d", len(q.Choices))
					}
					for _, c := range q.Choices {
						if !strings.HasPrefix(c.Value, prefix) {
							t.Errorf("別ルートの定型応答: %s", c.Value)
						}
					}
				}
				json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": selected}}})
			}))
			defer srv.Close()
			c := Client{Endpoint: srv.URL, APIKey: "fixture", Instructions: "合成の振り分け指示"}
			got, err := c.Decide(t.Context(), "A: 合成の文脈", "", "テスト", "")
			if err != nil || got.Delegate != (tc.tier != "") || got.Tier != tc.tier || got.Reply != tc.want {
				t.Fatal(got, err)
			}
			wantCalls := 2
			if tc.route == "ignore" {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatalf("calls=%d want=%d", calls, wantCalls)
			}
		})
	}
}

func TestAllChoicesUseOriginalPhraseIDs(t *testing.T) {
	seen := map[string]bool{}
	for i, p := range patterns {
		delegate := i >= len(patterns)-ackCount
		c := patternChoice(p, delegate)
		if seen[c.Value] {
			t.Fatal("重複ID", c)
		}
		seen[c.Value] = true
		t.Run(c.Value, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var got struct{ Questions []question }
				json.NewDecoder(r.Body).Decode(&got)
				selected := c.Value
				if len(got.Questions[0].Choices) == 5 {
					selected = "respond"
					if delegate {
						selected = "low"
					}
				}
				json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": selected}}})
			}))
			defer srv.Close()
			client := Client{Endpoint: srv.URL, APIKey: "fixture", Phrases: &PhraseStore{phrases: map[string][]string{p.Value: {"保存済みの文"}}}}
			got, err := client.Decide(t.Context(), "", "", "合成の発話", "")
			if err != nil || got.Delegate != delegate || got.Reply != "保存済みの文" {
				t.Fatal(got, err)
			}
		})
	}
}

func TestSecondChoiceFailureDoesNotDiscardDelegation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got struct{ Questions []question }
		json.NewDecoder(r.Body).Decode(&got)
		selected := "high"
		if len(got.Questions[0].Choices) != 5 {
			selected = "respond__hello"
		}
		json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": selected}}})
	}))
	defer srv.Close()
	got, err := (Client{Endpoint: srv.URL, APIKey: "fixture"}).Decide(t.Context(), "", "", "考えて", "")
	if err == nil || !got.Delegate || got.Tier != types.BrainTierHigh || got.Reply != "" {
		t.Fatal(got, err)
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
		if err != nil || !reflect.DeepEqual(got.Variants("hello"), out["hello"]) {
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
			got, err := c.Decide(t.Context(), "", "", "合成の発話", "")
			if err == nil || got.Reply != "" || got.Delegate {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
}

func TestRouteAndPhraseUsageAreRecordedSeparately(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.jsonl")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store, err := aiusage.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got struct{ Questions []question }
		json.NewDecoder(r.Body).Decode(&got)
		selected := "delegate__check_request"
		tokens := 2000
		if len(got.Questions[0].Choices) == 5 {
			selected = "low"
			tokens = 1000
		}
		json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": selected}}, "usage": map[string]any{"input_tokens": tokens, "output_tokens": 0, "input_tokens_details": map[string]int{"cached_tokens": 0, "cache_write_tokens": 0}}})
	}))
	defer srv.Close()
	got, err := (Client{Endpoint: srv.URL, APIKey: "fixture", Usage: store}).Decide(ctx, "", "", "明日の予定を確認して", "voice")
	if err != nil || got.Tier != types.BrainTierLow {
		t.Fatal(got, err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		completed := map[string]int64{}
		for _, line := range strings.Split(string(raw), "\n") {
			var e struct {
				Kind string
				Call *aiusage.Call
			}
			if json.Unmarshal([]byte(line), &e) == nil && e.Kind == "finish_call" && e.Call != nil && e.Call.Usage != nil {
				completed[e.Call.ID] = *e.Call.Usage.Input
			}
		}
		if completed["voice/voice_route"] == 1000 && completed["voice/voice_phrase"] == 2000 && len(completed) == 2 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(completed, string(raw))
		}
		time.Sleep(time.Millisecond * 10)
	}
}

func TestSelectedPhraseChoosesSavedVariant(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got struct{ Questions []question }
		json.NewDecoder(r.Body).Decode(&got)
		selected := "delegate__operation_request"
		if len(got.Questions[0].Choices) == 5 {
			selected = "low"
		}
		json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": selected}}})
	}))
	defer srv.Close()
	c := Client{Endpoint: srv.URL, APIKey: "fixture", Phrases: &PhraseStore{phrases: map[string][]string{"operation_request": {"試してみるよ。", "任せてね。", "やってみます。"}}}}
	seen := map[string]bool{}
	for range 32 {
		got, err := c.Decide(t.Context(), "", "", "操作して", "")
		if err != nil || !got.Delegate {
			t.Fatal(got, err)
		}
		seen[got.Reply] = true
	}
	if len(seen) < 2 {
		t.Fatal(seen)
	}
	for reply := range seen {
		if reply != "試してみるよ。" && reply != "任せてね。" && reply != "やってみます。" {
			t.Fatal(reply)
		}
	}
}

// 確認への返事を、元の依頼・発話済みの質問・委譲状態と一緒に判定へ渡す。
func TestConfirmationAsContinuationOfTask(t *testing.T) {
	history := "U: 資料の項目を表にして。\nA: 一件だけ分かったよ。\nA: それだけでまとめればいい？"
	notes := "[委譲済]"
	transcript := "はい、大丈夫です。"
	count := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Questions []question
			Input     []struct{ Content []struct{ Text string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		count++
		if len(payload.Input) != 1 || len(payload.Input[0].Content) != 1 || payload.Input[0].Content[0].Text != history+"\n"+notes+"\nuser: "+transcript {
			t.Errorf("確認質問と返事が同じ入力にありません: %+v", payload.Input)
		}
		q := payload.Questions[0]
		choice := "medium"
		if count == 1 {
			if len(q.Choices) != 5 || !strings.Contains(q.Instructions, "未回答の確認質問") || !strings.Contains(q.Instructions, "未読本文") || !strings.Contains(q.Instructions, "必ず low/medium/high で委譲する") {
				t.Error("確認への返事と相槌を区別する指示がありません")
			}
		} else {
			choice = "delegate__operation_request"
			if len(q.Choices) != ackCount {
				t.Errorf("委譲時の一次応答の候補数が違います: %d", len(q.Choices))
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": choice}}})
	}))
	defer api.Close()
	got, err := (Client{Endpoint: api.URL, APIKey: "fixture"}).Decide(t.Context(), history, notes, transcript, "")
	if err != nil || !got.Delegate || got.Tier != types.BrainTierMedium || got.Reply == "" || count != 2 {
		t.Fatal(got, err, count)
	}
}

func TestDecideOmitsRecentlyUsedPatterns(t *testing.T) {
	for _, route := range []string{"respond", "medium"} {
		t.Run(route, func(t *testing.T) {
			recent := []Result{{Pattern: "hello", Reply: "こんにちは。"}, {Pattern: "delegate_wait", Reply: "ちょっと待ってね。"}, {Pattern: "delegate_short_yes", Reply: "うん。"}}
			calls := 0
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload struct{ Questions []question }
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Error(err)
					return
				}
				q := payload.Questions[0]
				calls++
				selected := route
				if calls == 2 {
					for _, c := range q.Choices {
						switch c.Value {
						case "respond__hello", "delegate__wait", "delegate__short_yes", "respond__short_yes":
							t.Errorf("直近の選択肢が残っています: %s", c.Value)
						}
					}
					selected = q.Choices[0].Value
				}
				json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": selected}}})
			}))
			defer endpoint.Close()
			c := Client{Endpoint: endpoint.URL, Recent: recent}
			result, err := c.Decide(t.Context(), "", "", "test", "")
			if err != nil || result.Pattern == "" || result.Reply == "" || calls != 2 {
				t.Fatal(result, err, calls)
			}
		})
	}
}
