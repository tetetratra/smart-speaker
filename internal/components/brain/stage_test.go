package brain

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/progressspeech"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type lightTool struct{ calls []map[string]any }

type contextTool struct{ raw string }

func (t *contextTool) Name() string { return "switchbot_execute_scene" }
func (t *contextTool) Run(ctx context.Context, _ map[string]any) (map[string]any, error) {
	t.raw = string(execution.DeliveryContext(ctx))
	return map[string]any{"accepted": true}, nil
}

// 依頼元をツールの後続通知へ引き継ぎ、別の入力が最後にあっても対象の入力へ答える。
func TestNamedReplyKeepsSenderAndTargetAcrossToolCall(t *testing.T) {
	api := &fakeAPI{replies: []string{
		`{"id":"r1","output":[{"type":"function_call","call_id":"c1","name":"switchbot_execute_scene","arguments":"{}"}]}`,
		`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":\"検証AI\",\"text\":\"受け付けた。\",\"reference\":\"あとで結果が届く。\"}"}]}]}`,
	}}
	tool := &contextTool{}
	s := testStage(t, api, tool)
	s.cfg.Recipients = func() []string { return []string{"検証AI"} }
	input := types.ConversationInput{ID: "external", Role: types.RoleUserPost, Sender: "検証AI", Record: types.ConversationRecord{Text: "作業を依頼する"}}
	s.think(context.Background(), types.BrainRequest{RequestID: "named", Input: &input})
	got := records(s)
	if len(got) != 2 || !got[1].RetainTitleOnly || !got[1].UserAlreadyKnows || got[1].Title != "検証AI宛て" || got[1].Sender != "brain" || got[1].Recipient != "検証AI" || got[1].TextRecord().Text != "受け付けた。\n## 参考\nあとで結果が届く。" || got[1].decision.Reference != "" {
		t.Fatal(got)
	}
	if got[1].RealtimeContext {
		t.Fatal("外部AI向けの返答・補足を判断AIへ渡す指定にしない")
	}
	if tool.raw != `{"reply_to":"検証AI"}` {
		t.Fatal(tool.raw)
	}
	prompt := promptText(api.payloads[0])
	if !strings.Contains(prompt[strings.Index(prompt, "## 今回応答する入力"):], "作業を依頼する") {
		t.Fatal(prompt)
	}
	format := api.payloads[0]["text"].(map[string]any)["format"].(map[string]any)
	if format["type"] != "json_schema" {
		t.Fatal(format)
	}
}

// 補足は読み上げ本文へ混ぜず、構造化レスポンスのまま記録する。
func TestReplySeparatesSpeechAndReference(t *testing.T) {
	api := &fakeAPI{replies: []string{`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":null,\"text\":\"画像は読めるよ。\",\"follow_up_on_silence\":true,\"reference\":\"追加の説明：https://example.com\",\"no_reply\":false}"}]}]}`}}
	s := testStage(t, api, &lightTool{})
	s.think(context.Background(), types.BrainRequest{RequestID: "reference"})
	got := records(s)
	if len(got) != 2 || !got[0].UserAlreadyKnows || !got[1].UserAlreadyKnows || got[0].Title != "補足（読み上げない）" || got[0].Role != types.RoleBackground || got[1].Role != types.RoleAgentReply || got[0].TextRecord().Text != "追加の説明：https://example.com" || got[1].TextRecord().Text != "画像は読めるよ。" || got[1].decision.Reference != got[0].TextRecord().Text {
		t.Fatal(got)
	}
	if !got[0].RealtimeContext || got[1].RealtimeContext {
		t.Fatal("判断AIへの補足と読み上げ前の返答を区別する")
	}
	format := api.payloads[0]["text"].(map[string]any)["format"].(map[string]any)
	schema := format["schema"].(map[string]any)
	properties := schema["properties"].(map[string]any)
	if !got[1].decision.FollowUpOnSilence || properties["follow_up_on_silence"].(map[string]any)["type"] != "boolean" || properties["reference"] == nil {
		t.Fatal(schema)
	}
	required := schema["required"].([]any)
	found, follow := false, false
	for _, name := range required {
		if name == "follow_up_on_silence" {
			follow = true
		}
		if name == "reference" {
			found = true
		}
	}
	if !found || !follow {
		t.Fatal(required)
	}
}

func TestSpeechSanitizedToEmptyDoesNotRequestRegeneration(t *testing.T) {
	api := &fakeAPI{replies: []string{`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":null,\"text\":\"https://example.com\",\"reference\":\"付随情報です。\",\"no_reply\":false}"}]}]}`}}
	s := testStage(t, api, &lightTool{})
	s.think(context.Background(), types.BrainRequest{RequestID: "empty-after-sanitizing"})
	got := records(s)
	if len(got) != 1 || got[0].TextRecord().Text != failedText || got[0].decision.Reference != "" {
		t.Fatal(got)
	}
}

func TestFailedReplyStaysWithExternalSender(t *testing.T) {
	for _, reply := range []string{`broken`, `{"output":[]}`, `{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":\"未登録\",\"text\":\"結果\"}"}]}]}`} {
		s := testStage(t, &fakeAPI{replies: []string{reply}}, &lightTool{})
		input := types.ConversationInput{Sender: "検証AI", Record: types.ConversationRecord{}}
		s.think(context.Background(), types.BrainRequest{Input: &input})
		got := records(s)
		if len(got) != 1 || got[0].Recipient != "検証AI" {
			t.Fatal(got)
		}
	}
}

func TestNotificationFindsOriginalSender(t *testing.T) {
	input := types.ExternalInput(types.ConversationInput{Source: "claude_code", Record: types.ConversationRecord{}}, json.RawMessage(`{"reply_to":"検証AI"}`))
	if got := (types.BrainRequest{Input: &input, DeliveryReplyTo: "検証AI"}).ReplyTo(); got != "検証AI" {
		t.Fatal(got)
	}
}

func (l *lightTool) Name() string { return "switchbot_execute_scene" }
func (l *lightTool) Run(_ context.Context, args map[string]any) (map[string]any, error) {
	l.calls = append(l.calls, args)
	return map[string]any{"ok": true}, nil
}

type fakeAPI struct {
	mu       sync.Mutex
	payloads []map[string]any
	replies  []string
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var payload map[string]any
	_ = json.NewDecoder(r.Body).Decode(&payload)
	f.payloads = append(f.payloads, payload)
	reply := f.replies[0]
	f.replies = f.replies[1:]
	_, _ = w.Write([]byte(reply))
}

func testStage(t *testing.T, api *fakeAPI, tool tools.Handler) *stage {
	t.Helper()
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := history.Append(types.ConversationInput{ID: "1", Role: types.RoleUser, CreatedAt: time.Now(), Record: types.ConversationRecord{Text: "電気消して"}}); err != nil {
		t.Fatal(err)
	}
	memories, err := memory.NewStore(filepath.Join(t.TempDir(), "memories.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := memories.Upsert(memory.UpsertInput{Content: "寝室の照明はシーン名『消灯』"}); err != nil {
		t.Fatal(err)
	}
	gen := generation.NewStore()
	gen.Next()
	return &stage{node: &graph.Stage{Downstream: make(chan types.Event, 20)}, cfg: Config{APIKey: "local-test", Endpoint: server.URL, Client: server.Client(),
		Model: "brain-model", ReasoningEffort: "low",
		Instructions: "頭脳AIの指示", Tools: func() []any { return []any{map[string]any{"type": "function", "name": "switchbot_execute_scene"}} },
		Executor: execution.New(map[string]tools.Handler{"switchbot_execute_scene": tool}), History: history, Memory: memories, Generation: gen}}
}

type emittedRecord struct {
	types.ConversationInput
	decision types.EventBrainDecision
}

func records(s *stage) []emittedRecord {
	var got []emittedRecord
	for len(s.node.Downstream) > 0 {
		switch e := (<-s.node.Downstream).(type) {
		case types.EventConversationInput:
			got = append(got, emittedRecord{ConversationInput: e.ConversationInput})
		case types.EventBrainDecision:
			got = append(got, emittedRecord{ConversationInput: e.Record, decision: e})
		}
	}
	return got
}

// 頭脳AIが答えを用意する間は起こさず、話す側に半覚醒の目印を引き継ぐ。
func TestThinkPreservesWakeOnAnswer(t *testing.T) {
	for _, wake := range []bool{true, false} {
		api := &fakeAPI{replies: []string{`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\": null, \"text\": \"休憩の時間です\"}"}]}]}`}}
		s := testStage(t, api, &lightTool{})
		s.think(context.Background(), types.BrainRequest{RequestID: "reminder", Wake: wake})
		got := records(s)
		if len(got) != 1 {
			t.Fatal(got)
		}
		actual := got[0].decision.Wake
		if actual != wake {
			t.Fatal(got)
		}
	}
}

// ツールを呼んで結果を次の呼び出しに戻し、最後に話す内容を記録として返す。ツールの記録はユーザーに見せ、話す内容はユーザー向け通知に重ねない。
func TestThinkCallsToolsAndReturnsAnswer(t *testing.T) {
	api := &fakeAPI{replies: []string{
		`{"id":"resp_1","output":[{"type":"reasoning","id":"rs_1"},{"type":"function_call","call_id":"call1","name":"switchbot_execute_scene","arguments":"{\"scene\":\"消灯\"}"}]}`,
		`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\": null, \"text\": \"寝室の電気を消したよ。\"}"}]}]}`,
	}}
	tool := &lightTool{}
	s := testStage(t, api, tool)
	s.think(context.Background(), types.BrainRequest{RequestID: "req1", GenerationID: s.cfg.Generation.Current()})
	if len(tool.calls) != 1 || tool.calls[0]["scene"] != "消灯" {
		t.Fatal(tool.calls)
	}
	got := records(s)
	if len(got) != 2 {
		t.Fatal(got)
	}
	if call := got[0]; call.Role != types.RoleTool || !strings.HasSuffix(call.ID, "/call1") || call.UserAlreadyKnows || !call.ModelAlreadyKnows {
		t.Fatal(call)
	}
	answer := got[1]
	if answer.Source != types.BrainSource || answer.Role != types.RoleAgentReply || answer.TextRecord().Text != "寝室の電気を消したよ。" || answer.decision.RequestID != "req1" || !answer.UserAlreadyKnows || !answer.ModelAlreadyKnows {
		t.Fatal(answer)
	}
	first := api.payloads[0]
	if first["model"] != "brain-model" || first["reasoning"].(map[string]any)["effort"] != "low" || first["store"] != true || first["previous_response_id"] != nil || first["prompt_cache_options"].(map[string]any)["ttl"] != "12h" {
		t.Fatal(first)
	}
	prompt := promptText(first)
	if !strings.Contains(prompt, "電気消して") || !strings.Contains(prompt, "寝室の照明はシーン名『消灯』") {
		t.Fatal("履歴と長期メモリを渡していません", prompt)
	}
	// 毎回変わる日時は、キャッシュを崩さないよう指示ではなく入力の末尾に置く。
	if first["instructions"] != "頭脳AIの指示" || !strings.Contains(prompt[strings.Index(prompt, "## 依頼"):], "## 現在の日時") {
		t.Fatal("日時の置き場所が違います", first["instructions"])
	}
	var names []string
	for _, tool := range first["tools"].([]any) {
		m := tool.(map[string]any)
		names = append(names, m["type"].(string)+":"+func() string { s, _ := m["name"].(string); return s }())
	}
	if strings.Join(names, ",") != "function:switchbot_execute_scene,web_search:" {
		t.Fatal("組み込みの web_search を渡していません", names)
	}
	// 2回目は、1回目の応答の続きとして、関数の結果だけを送る（組み込みの Web 検索の内容を引き継ぐため）。
	second := api.payloads[1]
	input := second["input"].([]any)
	if second["previous_response_id"] != "resp_1" || len(input) != 1 || input[0].(map[string]any)["type"] != "function_call_output" || input[0].(map[string]any)["call_id"] != "call1" {
		t.Fatal(second)
	}
}

// promptText は、入力の最初のメッセージの文章をつなげて返す。
func promptText(payload map[string]any) string {
	var text strings.Builder
	for _, part := range payload["input"].([]any)[0].(map[string]any)["content"].([]any) {
		if value, ok := part.(map[string]any)["text"].(string); ok {
			text.WriteString(value)
		}
	}
	return text.String()
}

// 長期メモリの末尾に12時間もつ境目を、履歴に12時間の境目を置く。前回の履歴で始まるときは、前回の末尾と今回の末尾の2か所に置き、毎回変わる依頼と日時には置かない。
func TestPromptPutsCacheBreakpointsAtMemoryAndHistoryEnds(t *testing.T) {
	s := testStage(t, &fakeAPI{}, &lightTool{})
	parts := func() []map[string]any {
		var m map[string]any
		raw, candidate, err := s.prompt(types.BrainRequest{}, s.requestSettings(nil, s.modelFor("")))
		if err != nil {
			t.Fatal(err)
		}
		s.checkpoint.commit(candidate)
		_ = json.Unmarshal(raw, &m)
		var out []map[string]any
		for _, part := range m["content"].([]any) {
			out = append(out, part.(map[string]any))
		}
		return out
	}
	// ttls は、各区切りの境目の TTL を並べる。境目がなければ "-"、TTL の指定がなければ ""（リクエストの 12h に従う）。
	ttls := func(parts []map[string]any) string {
		var out []string
		for _, part := range parts {
			breakpoint, ok := part["prompt_cache_breakpoint"].(map[string]any)
			if !ok {
				out = append(out, "-")
				continue
			}
			ttl, _ := breakpoint["ttl"].(string)
			out = append(out, ttl)
		}
		return strings.Join(out, ",")
	}
	first := parts()
	if ttls(first) != "12h,-,,-" || !strings.Contains(first[0]["text"].(string), "消灯") || strings.Contains(first[0]["text"].(string), "電気消して") ||
		!strings.Contains(first[3]["text"].(string), "## 現在の日時") {
		t.Fatal(first)
	}
	if err := s.cfg.History.Append(types.ConversationInput{ID: "2", Role: types.RoleUser, CreatedAt: time.Now(), Record: types.ConversationRecord{Text: "ありがとう"}}); err != nil {
		t.Fatal(err)
	}
	second := parts()
	if ttls(second) != "12h,-,,,-" || second[0]["text"] != first[0]["text"] || second[1]["text"] != first[1]["text"] || second[2]["text"] != first[2]["text"] || !strings.Contains(second[3]["text"].(string), "ありがとう") {
		t.Fatal(second)
	}
	// 長期メモリが変わったので、同じ会話の並びでも以前の境目では照合できない。
	if _, _, err := s.cfg.Memory.Upsert(memory.UpsertInput{Content: "朝はコーヒーを飲む"}); err != nil {
		t.Fatal(err)
	}
	if err := s.cfg.History.Append(types.ConversationInput{ID: "3", Role: types.RoleUser, CreatedAt: time.Now(), Record: types.ConversationRecord{Text: "続けて"}}); err != nil {
		t.Fatal(err)
	}
	if third := parts(); ttls(third) != "12h,-,-,-,,-" {
		t.Fatal(third)
	}
}

// 何も出力しなくても黙らず、短く締める内容を返す。失敗したら、そのことを伝える内容を返す。
func TestThinkReportsNothingToSayAndFailure(t *testing.T) {
	api := &fakeAPI{replies: []string{`{"output":[]}`, `broken`}}
	s := testStage(t, api, &lightTool{})
	s.think(context.Background(), types.BrainRequest{RequestID: "empty"})
	empty := records(s)[0]
	if empty.TextRecord().Text != nothingToSayText || api.payloads[0]["model"] != "brain-model" {
		t.Fatal(empty)
	}
	s.think(context.Background(), types.BrainRequest{RequestID: "failed"})
	failed := records(s)[0]
	if failed.TextRecord().Text != failedText {
		t.Fatal(failed)
	}
}

// ユーザーが話し足して世代が進んだら、次の API 呼び出しをせずにやめ、打ち切ったことを返す。呼んだツールの記録は残す。
func TestThinkStopsWhenGenerationAdvances(t *testing.T) {
	api := &fakeAPI{replies: []string{
		`{"output":[{"type":"function_call","call_id":"call1","name":"switchbot_execute_scene","arguments":"{}"}]}`,
	}}
	tool := &lightTool{}
	s := testStage(t, api, tool)
	gen := s.cfg.Generation.Current()
	s.cfg.Executor = execution.New(map[string]tools.Handler{"switchbot_execute_scene": advancing{tool: tool, gen: s.cfg.Generation}})
	s.think(context.Background(), types.BrainRequest{RequestID: "req1", GenerationID: gen})
	got := records(s)
	if len(api.payloads) != 1 || len(got) != 2 || got[0].Role != types.RoleTool || got[1].TextRecord().Text != abortedText {
		t.Fatal(len(api.payloads), got)
	}
}

// advancing は、実行中にユーザーが話し始めて世代が進んだことにするツール。
type advancing struct {
	tool *lightTool
	gen  *generation.Store
}

func (a advancing) Name() string { return a.tool.Name() }
func (a advancing) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	a.gen.Next()
	return a.tool.Run(ctx, args)
}

// 話す内容から、組み込みの web_search が混ぜる引用の印・出典のリンク・Markdown の強調を取り除く。
func TestSpeakableRemovesCitationsLinksAndEmphasis(t *testing.T) {
	for in, want := range map[string]string{
		"本セールは、**12月7日（月）23時59分まで**。([example.com](https://example.com/a?utm_source=openai))": "本セールは、12月7日（月）23時59分まで。",
		"在庫は変わるよ。 \ue200cite\ue202turn0search0\ue202turn1search0\ue201":                       "在庫は変わるよ。",
		"詳しくは[公式サイト](https://example.com)を見てね。https://example.com/b":                          "詳しくは公式サイトを見てね。",
	} {
		if got := speakable(in); got != want {
			t.Fatalf("%q => %q", in, got)
		}
	}
}

func TestThinkExplicitNoReply(t *testing.T) {
	const silentOutput = `{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":null,\"text\":\"\",\"no_reply\":true}"}]}]}`
	api := &fakeAPI{replies: []string{silentOutput}}
	s := testStage(t, api, &lightTool{})
	s.think(context.Background(), types.BrainRequest{RequestID: "silent", Wake: true})
	if got := records(s); len(got) != 0 {
		t.Fatal(got)
	}
	api.replies = []string{silentOutput}
	s.think(context.Background(), types.BrainRequest{RequestID: "silent", GenerationID: s.cfg.Generation.Current(), Tier: types.BrainTierLow})
	got := records(s)[0]
	if !got.UserAlreadyKnows || got.TextRecord().Text != "" || !got.decision.NoReply || got.decision.RequestID != "silent" || got.Title != "brain (low)" || got.Source != types.BrainSource {
		t.Fatal(got)
	}
}

func TestProgressContinuesSameRequest(t *testing.T) {
	const progress = "もう少し調べているよ。"
	const answer = "調査が終わったよ。"
	call := func(id, name, args string) map[string]string {
		return map[string]string{"type": "function_call", "call_id": id, "name": name, "arguments": args}
	}
	args, _ := json.Marshal(map[string]string{"text": progress})
	first, _ := json.Marshal(map[string]any{"id": "r1", "output": []any{call("progress", progressspeech.Name, string(args)), call("other", "switchbot_execute_scene", "{}"), call("second", progressspeech.Name, string(args))}})
	final, _ := json.Marshal(map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": `{"recipient":null,"text":"` + answer + `","follow_up_on_silence":true}`}}}}})
	for _, tc := range []struct {
		name  string
		input types.ConversationInput
		allow bool
	}{
		{"音声", types.ConversationInput{Role: types.RoleUser, Source: types.RealtimeSource}, true},
		{"文字", types.ConversationInput{Role: types.RoleUserPost, Source: types.TextInputSource}, true},
		{"外部AI", types.ConversationInput{Role: types.RoleUserPost, Source: "http", Sender: "検証AI"}, false},
		{"通知", types.ConversationInput{Role: types.RoleBackground, Source: "shell"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &fakeAPI{replies: []string{string(first), string(final)}}
			light := &lightTool{}
			s := testStage(t, api, light)
			s.cfg.Executor = execution.New(map[string]tools.Handler{progressspeech.Name: progressspeech.Tool{}, light.Name(): light})
			req := types.BrainRequest{RequestID: "progress", Input: &tc.input}
			if tc.input.Source == types.RealtimeSource {
				req.Tier = types.BrainTierMedium
			}
			s.think(t.Context(), req)
			got := records(s)
			var interim int
			for _, r := range got {
				if r.Role == types.RoleAgentReply && req.Tier == types.BrainTierMedium && (r.Title != "brain (medium)" || r.Source != types.BrainSource) {
					t.Fatal(r)
				}
				if r.decision.Interim {
					interim++
					if r.TextRecord().Text != progress || r.decision.FollowUpOnSilence || r.Recipient != "" {
						t.Fatal(r)
					}
				}
			}
			want := 0
			if tc.allow {
				want = 1
			}
			if interim != want || len(light.calls) != 1 || len(api.payloads) != 2 || got[len(got)-1].TextRecord().Text != answer || got[len(got)-1].decision.Interim {
				t.Fatal(got)
			}
			second := api.payloads[1]
			outputs := second["input"].([]any)
			if second["previous_response_id"] != "r1" || len(outputs) != 3 || outputs[2].(map[string]any)["call_id"] != "second" || !strings.Contains(outputs[2].(map[string]any)["output"].(string), "error") {
				t.Fatal(second)
			}
		})
	}
}

func TestSilenceOriginIsPassedToAsyncTool(t *testing.T) {
	tool := &contextTool{}
	api := &fakeAPI{replies: []string{
		`{"id":"r1","output":[{"type":"function_call","call_id":"c1","name":"switchbot_execute_scene","arguments":"{}"}]}`,
		`{"output":[{"type":"message","content":[{"type":"output_text","text":"{\"no_reply\":true}"}]}]}`,
	}}
	s := testStage(t, api, tool)
	s.think(t.Context(), types.BrainRequest{RequestID: "silence", GenerationID: s.cfg.Generation.Current(),
		Silence: &types.SilenceFollowup{Number: 3, Reply: types.ConversationInput{Record: types.ConversationRecord{Text: "前の段落"}}, Context: t.Context()}})
	if !strings.Contains(promptText(api.payloads[0]), "3回目の追い発話") {
		t.Fatal("頭脳AIに追い発話の回数が渡らない")
	}
	if tool.raw != `{"silence_followup":true}` {
		t.Fatal(tool.raw)
	}
	got := records(s)
	if len(got) != 2 || !got[1].decision.NoReply {
		t.Fatal(got)
	}
}

func TestSilenceMalformedReplyIsNotAnExplicitNoReply(t *testing.T) {
	for name, final := range map[string]string{
		"本文が空":        `{"recipient":null,"text":"","no_reply":false}`,
		"音声用に整えた本文が空": `{"recipient":null,"text":"https://example.invalid/","no_reply":false}`,
		"形式が違う":       `これはJSONではありません`,
		"登録されていない相手":  `{"recipient":"知らない相手","text":"本文","no_reply":false}`,
	} {
		t.Run(name, func(t *testing.T) {
			out, _ := json.Marshal(map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": final}}}}})
			s := testStage(t, &fakeAPI{replies: []string{string(out)}}, &lightTool{})
			s.think(t.Context(), types.BrainRequest{RequestID: "silence", GenerationID: s.cfg.Generation.Current(),
				Silence: &types.SilenceFollowup{Reply: types.ConversationInput{Record: types.ConversationRecord{Text: "前の返答"}}, Context: t.Context()}})
			got := records(s)
			if len(got) != 1 || got[0].Error == "" || got[0].decision.NoReply {
				t.Fatal(got)
			}
		})
	}
}

func TestSilenceDoesNotRepeatPreviousText(t *testing.T) {
	const body = "前と同じ本文。"
	ordinary, _ := json.Marshal(map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]string{
		"type": "output_text", "text": `{"recipient":null,"text":"前と同じ本文。","no_reply":false}`,
	}}}}})
	s := testStage(t, &fakeAPI{replies: []string{string(ordinary)}}, &lightTool{})
	s.think(t.Context(), types.BrainRequest{RequestID: "silence", GenerationID: s.cfg.Generation.Current(), Silence: &types.SilenceFollowup{Reply: types.ConversationInput{Record: types.ConversationRecord{Text: body}}, Context: t.Context()}})
	if got := records(s); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestVoiceTierUsesSameModelAcrossToolCalls(t *testing.T) {
	for _, tc := range []struct {
		tier          types.BrainTier
		model, effort string
	}{
		{types.BrainTierLow, "cheap", "none"},
		{types.BrainTierMedium, "cheap", "medium"},
		{types.BrainTierHigh, "strong", "high"},
		{"", "brain-model", "low"},
	} {
		t.Run(string(tc.tier), func(t *testing.T) {
			api := &fakeAPI{replies: []string{
				`{"id":"response1","output":[{"type":"function_call","call_id":"call1","name":"switchbot_execute_scene","arguments":"{}"}]}`,
				`{"id":"response2","output":[{"type":"message","content":[{"type":"output_text","text":"{\"recipient\":null,\"text\":\"確認しました。\",\"reference\":\"\",\"no_reply\":false,\"follow_up_on_silence\":false}"}]}]}`,
			}}
			tool := &contextTool{}
			s := testStage(t, api, tool)
			usageCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			usage, err := aiusage.Open(usageCtx, filepath.Join(t.TempDir(), "usage.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			s.cfg.Usage = usage
			usage.Activate("voice", "tier-input")
			s.cfg.VoiceModels = map[types.BrainTier]ModelSettings{
				types.BrainTierLow:    {Model: "cheap", ReasoningEffort: "none"},
				types.BrainTierMedium: {Model: "cheap", ReasoningEffort: "medium"},
				types.BrainTierHigh:   {Model: "strong", ReasoningEffort: "high"},
			}
			s.think(t.Context(), types.BrainRequest{RequestID: "tier-test", Tier: tc.tier,
				Input: &types.ConversationInput{ID: "tier-input", Role: types.RoleUser, Source: types.RealtimeSource, Record: types.ConversationRecord{Text: "確認して"}}})
			if len(api.payloads) != 2 {
				t.Fatal(api.payloads)
			}
			for _, p := range api.payloads {
				if p["model"] != tc.model || p["reasoning"].(map[string]any)["effort"] != tc.effort {
					t.Fatalf("model=%v, reasoning=%v", p["model"], p["reasoning"])
				}
			}
			if api.payloads[1]["previous_response_id"] != "response1" {
				t.Fatal(api.payloads[1])
			}
			// 送信された推論強度が実際のAPI利用量の詳細にも記録されることを確認する。
			mux := http.NewServeMux()
			aiusage.RegisterHTTP(mux, usage)
			deadline := time.Now().Add(2 * time.Second)
			for {
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/ai-usage", nil))
				var report aiusage.Report
				if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
					t.Fatal(err)
				}
				if len(report.Rows) == 1 {
					summary := report.Rows[0].AI[aiusage.Brain]
					if summary != nil && summary.Calls == 2 {
						efforts := summary.ModelReasoningEfforts[tc.model]
						if len(efforts) != 1 || efforts[0] != tc.effort {
							t.Fatal(summary)
						}
						break
					}
				}
				if time.Now().After(deadline) {
					t.Fatal("利用量に推論強度が記録されていない")
				}
				time.Sleep(time.Millisecond)
			}

		})
	}
}

func TestModelSwitchKeepsHistoryCheckpointShape(t *testing.T) {
	rec := []types.ConversationInput{{ID: "one"}}
	content := []any{map[string]any{"type": "input_text", "text": "同じ履歴"}}
	a, err := makeCheckpoint("endpoint", map[string]any{"model": "cheap", "reasoning": map[string]any{"effort": "low"}, "instructions": "固定"}, rec, content)
	if err != nil {
		t.Fatal(err)
	}
	b, err := makeCheckpoint("endpoint", map[string]any{"model": "strong", "reasoning": map[string]any{"effort": "high"}, "instructions": "固定"}, rec, content)
	if err != nil || a != b {
		t.Fatal(a, b, err)
	}
	c, err := makeCheckpoint("endpoint", map[string]any{"model": "strong", "instructions": "変わった"}, rec, content)
	if err != nil || a == c {
		t.Fatal(a, c, err)
	}
}

func TestReplyTitleUsesTierForSuccessAndError(t *testing.T) {
	for _, tier := range []types.BrainTier{types.BrainTierLow, types.BrainTierMedium, types.BrainTierHigh, ""} {
		for _, response := range []string{
			`{"output":[{"type":"message","content":[{"type":"output_text","text":"{"recipient":null,"text":"確認しました。"}"}]}]}`,
			"invalid JSON",
		} {
			s := testStage(t, &fakeAPI{replies: []string{response}}, &lightTool{})
			s.think(t.Context(), types.BrainRequest{RequestID: "history-tier", Tier: tier})
			got := records(s)
			want := "brain"
			if tier != "" {
				want += " (" + string(tier) + ")"
			}
			if len(got) != 1 || got[0].Title != want || got[0].Source != types.BrainSource || got[0].Sender != types.BrainSource {
				t.Fatalf("tier=%q response=%q records=%+v", tier, response, got)
			}
		}
	}
}
