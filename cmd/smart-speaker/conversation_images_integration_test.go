package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	conversationapi "github.com/tetetratra/smart-speaker/internal/features/conversation"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// HTTP受付から記録・頭脳AI・読み上げ依頼までを通し、退避した画像は通常の応答に渡らないことを確認する。
func TestConversationImagesReachBrainAndSpokenReply(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name    string
		respond *bool
	}{
		{"default", nil}, {"explicit true", &yes}, {"history only", &no},
	} {
		t.Run(tc.name, func(t *testing.T) { testImageResponse(t, tc.respond) })
	}
}

func testImageResponse(t *testing.T, respond *bool) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	historyPath := filepath.Join(t.TempDir(), "history.json")
	history, err := conversationhistory.NewStore(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	received := make(chan []map[string]any, 3)
	type item struct {
		Role    string
		Type    string
		CallID  string `json:"call_id"`
		Content []map[string]any
		Output  json.RawMessage
	}
	recallOutputs := make(chan []item, 2)
	archivedAt := make(chan time.Time, 1)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Instructions string
			Previous     string            `json:"previous_response_id"`
			Cache        map[string]string `json:"prompt_cache_options"`
			Input        []item
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if payload.Instructions != "頭脳AIの指示" ||
			!maps.Equal(payload.Cache, map[string]string{"mode": "explicit", "ttl": "30m"}) || len(payload.Input) != 1 {
			http.Error(w, "request envelope changed", 400)
			return
		}
		sendCall := func(id, name string, args map[string]any) {
			raw, _ := json.Marshal(args)
			writeJSON(w, 200, map[string]any{"id": id, "output": []any{
				map[string]any{"type": "function_call", "call_id": id, "name": name, "arguments": string(raw)},
			}})
		}
		switch payload.Previous {
		case "search":
			if payload.Input[0].Type != "function_call_output" || payload.Input[0].CallID != "search" {
				http.Error(w, "search result envelope changed", 400)
				return
			}
			recallOutputs <- payload.Input
			var raw string
			var found struct {
				Records []struct {
					ImageIDs []string `json:"image_ids"`
				}
			}
			if len(payload.Input) != 1 || json.Unmarshal(payload.Input[0].Output, &raw) != nil ||
				json.Unmarshal([]byte(raw), &found) != nil {
				http.Error(w, "cannot find archived image references", 400)
				return
			}
			if len(found.Records) != 1 || len(found.Records[0].ImageIDs) != 5 {
				http.Error(w, "archived image references missing or time range too wide", 400)
				return
			}
			ids := found.Records[0].ImageIDs
			sendCall("image", "read-conversation-image", map[string]any{"image_ids": []string{ids[1], ids[2], ids[3], ids[1]}})
			return
		case "image":
			if payload.Input[0].Type != "function_call_output" || payload.Input[0].CallID != "image" {
				http.Error(w, "image result envelope changed", 400)
				return
			}
			recallOutputs <- payload.Input
		default:
			if payload.Previous != "" || payload.Input[0].Role != types.RoleUser {
				http.Error(w, "initial request envelope changed", 400)
				return
			}
			parts := payload.Input[0].Content
			received <- parts
			for _, part := range parts {
				if text, ok := part["text"].(string); ok && strings.Contains(text, "## 今回応答する入力") && strings.Contains(text, "退避した画像を探して") {
					select {
					case at := <-archivedAt:
						// 画像を記録した時刻だけを指定。同じ日の別の依頼は読み返さない。
						sendCall("search", "search-conversation-history", map[string]any{
							"start": at.Format(time.RFC3339Nano), "end": at.Add(time.Nanosecond).Format(time.RFC3339Nano),
						})
					default:
						http.Error(w, "archived timestamp missing", 400)
					}
					return
				}
			}
		}
		writeJSON(w, 200, map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": `{"recipient":null,"text":"写真についての回答です"}`}}}}})
	}))
	defer api.Close()
	gw := gateway.New()
	gen := generation.NewStore()
	flow, err := conversationflow.NewStage(conversationflow.Config{Generation: gen, Pause: playbackpause.NewStore()})
	if err != nil {
		t.Fatal(err)
	}
	brainStage, err := brain.NewStage(brain.Config{APIKey: "local", Model: "local", Endpoint: api.URL, Instructions: "頭脳AIの指示", History: history, Generation: gen, Executor: execution.New(nil)})
	if err != nil {
		t.Fatal(err)
	}
	spoken := make(chan types.ResponseRequest, 3)
	response := &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event)}
	response.Run = func(ctx context.Context) {
		defer close(response.Downstream)
		for {
			event, ok := response.Receive(ctx)
			if !ok {
				return
			}
			if event, ok := event.(types.EventResponseRequest); ok {
				spoken <- event.ResponseRequest
			}
		}
	}
	g := graph.New()
	wireGraph(g, appStages{gateway: gw.Stage(), recorder: conversationrecorder.NewStage(conversationrecorder.Config{History: history}), flow: flow, brain: brainStage, response: response})
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { cancel(); <-done; g.Close() }()
	mux := http.NewServeMux()
	conversationapi.RegisterHTTP(mux, &conversationapi.Service{History: history, Deliver: gw.Deliver})
	post := func(text string, images []string, flag *bool) {
		t.Helper()
		body := map[string]any{"text": text, "images": images}
		if flag != nil {
			body["model_should_respond"] = *flag
		}
		raw, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation/user", bytes.NewReader(raw)))
		if w.Code != 202 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	reply := func() []map[string]any {
		t.Helper()
		var parts []map[string]any
		select {
		case parts = <-received:
		case <-time.After(3 * time.Second):
			t.Fatal("画像が頭脳AIへ届きません")
		}
		select {
		case reply := <-spoken:
			if !strings.Contains(reply.Notice, "写真についての回答です") {
				t.Fatal(reply)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("読み上げ依頼が届きません")
		}
		return parts
	}
	var urls []string
	for _, shade := range []color.RGBA{{R: 255, A: 255}, {B: 255, A: 255}, {G: 255, A: 255}, {R: 120, A: 255}, {G: 120, A: 255}} {
		pic := image.NewRGBA(image.Rect(0, 0, 2, 2))
		pic.Set(0, 0, shade)
		var data bytes.Buffer
		if err := png.Encode(&data, pic); err != nil {
			t.Fatal(err)
		}
		urls = append(urls, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(data.Bytes()))
	}
	send := func(question string) []map[string]any {
		t.Helper()
		post(question, nil, nil)
		return reply()
	}
	text := "画像の違いを教えて（写真アルバムの番号A7）"
	if respond != nil && !*respond {
		text = " \t "
	}
	if respond != nil && !*respond {
		for _, invalid := range []map[string]any{
			{"text": " "},
			{"text": " ", "model_should_respond": false},
			{"text": " ", "images": []string{"invalid"}, "model_should_respond": false},
			{"text": " ", "images": urls},
			{"text": " ", "images": urls, "model_should_respond": true},
		} {
			raw, err := json.Marshal(invalid)
			if err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation/user", bytes.NewReader(raw)))
			if w.Code != http.StatusBadRequest {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	}
	post(text, urls, respond)
	if respond != nil && !*respond {
		deadline := time.Now().Add(3 * time.Second)
		for len(history.Snapshot()) == 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if len(history.Snapshot()) != 1 {
			t.Fatal("画像付きの記録が保存されません")
		}
		select {
		case <-received:
			t.Fatal("保存時に頭脳AIが呼ばれました")
		case <-spoken:
			t.Fatal("保存時に読み上げが発生しました")
		case <-time.After(50 * time.Millisecond):
		}
		post("画像の違いを教えて", nil, nil)
	}
	parts := reply()
	record := history.Snapshot()[0]
	if record.Role != types.RoleUserPost || len(record.Images) != len(urls) || record.Text != strings.TrimSpace(text) {
		t.Fatal(record)
	}
	check := func(parts []map[string]any, question string) {
		t.Helper()
		var text strings.Builder
		var images []string
		var imagePositions []int
		for i, part := range parts {
			if part["type"] == "input_text" {
				text.WriteString(part["text"].(string))
			}
			if part["type"] == "input_image" {
				images = append(images, part["image_url"].(string))
				imagePositions = append(imagePositions, i)
			}
		}
		if !slices.Equal(images, urls) {
			t.Fatal("画像の順序・内容が違います", len(images))
		}
		if !strings.Contains(text.String(), "user_post(text_input):") {
			t.Fatal("投稿がユーザー入力として頭脳AIへ渡りません", text.String())
		}
		// 本文の直後に、ID付きの画像が順に並ぶ。後続の返信や発話の後ろにまとめて送らない。
		first := imagePositions[0]
		if first < 2 || !strings.Contains(parts[first-2]["text"].(string), "[添付画像: "+record.Images[0].ID+"]") {
			t.Fatal("画像が対応する会話記録の直後にありません")
		}
		for i, image := range record.Images {
			if imagePositions[i] != first+2*i || parts[imagePositions[i]-1]["text"] != "添付画像: "+image.ID || strings.Count(text.String(), image.ID) < 2 {
				t.Fatal("履歴と画像の対応がありません")
			}
		}
		tail := parts[len(parts)-1]
		tailText := tail["text"].(string)
		if tail["prompt_cache_breakpoint"] != nil || !strings.Contains(tailText, "## 今回応答する入力") ||
			!strings.Contains(tailText, question) || !strings.Contains(tailText, "## 現在の日時") {
			t.Fatal("依頼や現在時刻の範囲が違います", tail)
		}
	}
	check(parts, "画像の違いを教えて")
	if respond == nil || *respond {
		last := parts[len(parts)-2]
		if last["type"] != "input_image" || last["prompt_cache_breakpoint"] == nil {
			t.Fatal("現在の発話の画像までキャッシュの境目に含めていません")
		}
	}
	second := send("最初の画像は何色？")
	check(second, "最初の画像は何色？")
	third := send("次の画像は何色？")
	check(third, "次の画像は何色？")
	checkImageHistoryPrefix(t, parts, second)
	checkImageHistoryPrefix(t, second, third)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation/images/"+record.Images[0].ID, nil))
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Fatal(w.Code, w.Header())
	}
	if err := history.ArchivePrefix([]types.ConversationRecord{record}); err != nil {
		t.Fatal(err)
	}
	for _, part := range send("最後の確認です") {
		if part["type"] == "input_image" || (part["type"] == "input_text" && strings.Contains(part["text"].(string), record.Images[0].ID)) {
			t.Fatal("退避した会話の画像か参照が再送されています")
		}
	}
	if respond == nil {
		archivedAt <- record.CreatedAt
		post("退避した画像を探して", nil, nil)
		for _, part := range reply() {
			if part["type"] == "input_image" || (part["type"] == "input_text" && strings.Contains(part["text"].(string), "写真アルバムの番号A7")) {
				t.Fatal("検索前の通常の入力に退避した記録が含まれます")
			}
		}
		search, image := <-recallOutputs, <-recallOutputs
		if len(search) != 1 || bytes.Contains(search[0].Output, []byte("data:image")) {
			t.Fatal("検索段階で画像が送られました")
		}
		var content []map[string]any
		if len(image) != 1 || json.Unmarshal(image[0].Output, &content) != nil || len(content) != 6 {
			t.Fatal("指定した3枚の添付画像だけを取得できません")
		}
		for i := range 3 {
			if content[2*i]["text"] != "添付画像: "+record.Images[i+1].ID ||
				content[2*i+1]["type"] != "input_image" || content[2*i+1]["image_url"] != urls[i+1] {
				t.Fatal("指定した添付画像と元発言を対応付けられません")
			}
		}
		for _, row := range history.Snapshot() {
			if strings.Contains(row.Text, "写真アルバムの番号A7") || strings.Contains(row.Output, "data:image") || len(row.Images) != 0 {
				t.Fatal("取得した本文や画像が会話履歴に複製されました")
			}
		}
		for _, part := range send("別の確認です") {
			if part["type"] == "input_image" || (part["type"] == "input_text" && strings.Contains(part["text"].(string), "写真アルバムの番号A7")) {
				t.Fatal("次の依頼に取得した原本が再送されました")
			}
		}
	}

	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation/images/"+record.Images[0].ID, nil))
	if w.Code != 404 {
		t.Fatal("退避後も画面用のAPIから画像を取得できます", w.Code)
	}

	// 再起動後も共有APIには出さず、明示的に原本を参照する経路だけから読み出せる。
	reopened, err := conversationhistory.NewStore(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	restartedMux := http.NewServeMux()
	conversationapi.RegisterHTTP(restartedMux, &conversationapi.Service{History: reopened})
	w = httptest.NewRecorder()
	restartedMux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation?since=2000-01-01T00:00:00Z", nil))
	if w.Code != 200 || strings.Contains(w.Body.String(), record.ID) {
		t.Fatal("再起動後の共有履歴に退避した記録が出ています", w.Code)
	}
	var original types.ConversationRecord
	if err := reopened.WalkOriginals(func(r types.ConversationRecord) bool {
		if r.ID == record.ID {
			original = r
			return false
		}
		return true
	}); err != nil || original.ID == "" || original.Text != record.Text || len(original.Images) != len(urls) {
		t.Fatal("再起動後に元の記録が読めません", err)
	}
	gotImages, err := reopened.ImageURLs([]types.ConversationRecord{original})
	if err != nil {
		t.Fatal("再起動後に元の画像が読めません", err)
	}
	for i, img := range original.Images {
		if gotImages[img.ID] != urls[i] {
			t.Fatal("再起動後の画像の内容か順序が違います")
		}
	}
}

// 直前の独立した依頼が書き込んだ境目を次の依頼にも付ける。
func checkImageHistoryPrefix(t *testing.T, previous, current []map[string]any) {
	t.Helper()
	// 動的な依頼を除く全履歴が、次の依頼の先頭と同じになる。
	end := len(previous) - 2
	if len(current) <= len(previous) || previous[end]["prompt_cache_breakpoint"] == nil || current[end]["prompt_cache_breakpoint"] == nil {
		t.Fatal("前回の履歴の末尾に再利用できる境目がありません")
	}
	hadImage := false
	for i := 0; i <= end; i++ {
		for _, key := range []string{"type", "text", "image_url"} {
			if previous[i][key] != current[i][key] {
				t.Fatalf("記録%dの%sが変わり、前回の履歴を再利用できません", i, key)
			}
		}
		hadImage = hadImage || current[i]["type"] == "input_image"
	}
	if !hadImage {
		t.Fatal("再利用できる先頭部分に画像がありません")
	}
	marks := 0
	for _, part := range current {
		if part["prompt_cache_breakpoint"] != nil {
			marks++
		}
	}
	if marks != 2 || current[len(current)-2]["prompt_cache_breakpoint"] == nil {
		t.Fatalf("履歴の境目は前回と今回の2個の想定です: %d", marks)
	}
}
