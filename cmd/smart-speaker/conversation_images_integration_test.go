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
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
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
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Instructions string
			Previous     string            `json:"previous_response_id"`
			Cache        map[string]string `json:"prompt_cache_options"`
			Tools        []struct{ Type string }
			Input        []struct {
				Role    string
				Content []map[string]any
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if payload.Instructions != "頭脳AIの指示" || payload.Previous != "" ||
			!maps.Equal(payload.Cache, map[string]string{"mode": "explicit", "ttl": "12h"}) ||
			len(payload.Input) != 1 || payload.Input[0].Role != types.RoleUser {
			http.Error(w, "request envelope changed", 400)
			return
		}
		// この構成では Web 検索以外のツールを登録していない。
		if len(payload.Tools) != 1 || payload.Tools[0].Type != "web_search" {
			http.Error(w, "unexpected tools in conversation request", 400)
			return
		}
		received <- payload.Input[0].Content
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
	registerConversationHTTP(mux, runtimeServices{History: history, Deliver: gw.Deliver})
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
			if !strings.Contains(reply.Text, "写真についての回答です") {
				t.Fatal(reply)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("読み上げ依頼が届きません")
		}
		return parts
	}
	var urls []string
	for i, shade := range []color.RGBA{{R: 255, A: 255}, {B: 255, A: 255}} {
		bounds := image.Rect(0, 0, 2, 2)
		if i == 0 {
			bounds = image.Rect(0, 0, 800, 1600)
		}
		pic := image.NewRGBA(bounds)
		for y := 0; y < bounds.Dy(); y++ {
			for x := 0; x < bounds.Dx(); x++ {
				pic.SetRGBA(x, y, shade)
			}
		}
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
	text := "画像の違いを教えて"
	if respond != nil && !*respond {
		text = " \t "
	}
	if respond != nil && !*respond {
		for _, invalid := range []map[string]any{
			{"text": " "},
			{"text": " ", "model_should_respond": false},
			{"text": " ", "images": []string{urls[0], "invalid"}, "model_should_respond": false},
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
		for len(history.Snapshot()) < len(urls) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if len(history.Snapshot()) != len(urls) {
			t.Fatal("画像が別々の行に保存されていません")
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
	rows := history.Snapshot()
	if len(rows) < 3 {
		t.Fatal("画像2件と本文が履歴にありません", rows)
	}
	var media []types.ConversationMediaRecord
	for _, row := range rows[:2] {
		image, ok := row.Record.(types.ConversationMediaRecord)
		if !ok || row.Role != types.RoleUserPost || row.Title != "画像" || row.ModelShouldRespond || !row.UserAlreadyKnows ||
			row.ModelAlreadyKnows || row.Subscribable || row.RealtimeContext || row.RetainTitleOnly {
			t.Fatal("画像は本文と分け、応答を求めず記録する想定です", row)
		}
		media = append(media, image)
	}
	record := rows[2]
	if record.Role != types.RoleUserPost || !record.ModelShouldRespond || record.TextRecord().Text != "画像の違いを教えて" {
		t.Fatal("画像の次に、応答を求める本文がありません", record)
	}
	select {
	case <-received:
		t.Fatal("一度の投稿で応答が複数回要求されました")
	case <-time.After(50 * time.Millisecond):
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
		if len(images) != 2 || images[1] != urls[1] {
			t.Fatal("画像の順序か、小さい画像の内容が違います", len(images))
		}
		resized := decodeTestImageURL(t, images[0])
		actual, err := png.Decode(bytes.NewReader(resized))
		if err != nil {
			t.Fatal(err)
		}
		if actual.Bounds().Size() != image.Pt(480, 960) || color.RGBAModel.Convert(actual.At(240, 480)) != (color.RGBA{R: 255, A: 255}) {
			t.Fatal("大きい画像の縦横比か内容が違います", actual.Bounds())
		}
		want := "user_post(text_input) 見出し=" + strconv.Quote(record.Title)
		if record.TextRecord().Text != "" {
			want += ": " + record.TextRecord().Text
		}
		if record.Title == "" || !strings.Contains(text.String(), want+"\n") {
			t.Fatal("投稿の種類・見出し・本文が頭脳AIに渡りません", text.String())
		}
		// 各画像は同じIDが付いた自分の記録の直後に来る。質問は画像2件の後。
		first := imagePositions[0]
		second := imagePositions[1]
		if first < 2 || second != first+3 || second+1 >= len(parts) ||
			!strings.Contains(parts[second+1]["text"].(string), want) {
			t.Fatal("画像2件の後に質問が来ていません", imagePositions)
		}
		for i, image := range media {
			pos := imagePositions[i]
			if !strings.Contains(parts[pos-2]["text"].(string), "[添付画像: "+image.MediaID+"]") ||
				parts[pos-1]["text"] != "添付画像: "+image.MediaID ||
				strings.Count(text.String(), image.MediaID) < 2 {
				t.Fatal("画像が対応する会話記録の直後にありません")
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
	last := parts[len(parts)-2]
	if last["type"] != "input_text" || !strings.Contains(last["text"].(string), record.TextRecord().Text) || last["prompt_cache_breakpoint"] == nil {
		t.Fatal("画像に続く質問までキャッシュの境目に含めていません")
	}
	second := send("最初の画像は何色？")
	check(second, "最初の画像は何色？")
	third := send("次の画像は何色？")
	check(third, "次の画像は何色？")
	checkImageHistoryPrefix(t, parts, second)
	checkImageHistoryPrefix(t, second, third)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation/images/"+media[0].MediaID, nil))
	// 保存・画面・頭脳AIで同じ縮小済みのデータを使う。元画像のファイルは追加しない。
	var resizedURL string
	for _, part := range parts {
		if part["type"] == "input_image" {
			resizedURL, _ = part["image_url"].(string)
			break
		}
	}
	want := decodeTestImageURL(t, resizedURL)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" ||
		!bytes.Equal(w.Body.Bytes(), want) || media[0].SizeBytes != len(want) {
		t.Fatal("画面・頭脳AI・履歴のサイズは同じ保存済み画像を指す想定です", w.Code, w.Header())
	}
	dir := filepath.Join(filepath.Dir(historyPath), "conversation-images")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatal("添付につき1ファイルだけを保存する想定です", err, files)
	}
	for _, img := range media {
		info, err := os.Stat(filepath.Join(dir, img.MediaID))
		if err != nil || info.Size() != int64(img.SizeBytes) {
			t.Fatal("添付の保存サイズがメタデータと一致しません", err)
		}
	}
	if err := history.ArchivePrefix(rows[:2]); err != nil {
		t.Fatal(err)
	}
	for _, part := range send("最後の確認です") {
		if part["type"] == "input_image" || (part["type"] == "input_text" && strings.Contains(part["text"].(string), media[0].MediaID)) {
			t.Fatal("退避した会話の画像か参照が再送されています")
		}
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation/images/"+media[0].MediaID, nil))
	if w.Code != 404 {
		t.Fatal("退避後も画面用のAPIから画像を取得できます", w.Code)
	}

	// 再起動後も共有APIには出さず、明示的に原本を参照する経路だけから読み出せる。
	reopened, err := conversationhistory.NewStore(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	restartedMux := http.NewServeMux()
	registerConversationHTTP(restartedMux, runtimeServices{History: reopened})
	w = httptest.NewRecorder()
	restartedMux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation?since=2000-01-01T00:00:00Z", nil))
	if w.Code != 200 || strings.Contains(w.Body.String(), rows[0].ID) || strings.Contains(w.Body.String(), rows[1].ID) {
		t.Fatal("再起動後の共有履歴に退避した画像の行が出ています", w.Code)
	}
	found := map[string]types.ConversationInput{}
	if err := reopened.WalkOriginals(func(r types.ConversationInput) bool {
		found[r.ID] = r
		return true
	}); err != nil {
		t.Fatal(err)
	}
	for i, image := range media {
		if original := found[rows[i].ID]; original.Record != image {
			t.Fatal("再起動後に元の画像の行が読めません", original)
		}
	}
	gotImages, err := reopened.ImageURLs([]types.ConversationInput{found[rows[0].ID], found[rows[1].ID]})
	if err != nil {
		t.Fatal("再起動後に元の画像が読めません", err)
	}
	if gotImages[media[0].MediaID] != resizedURL || gotImages[media[1].MediaID] != urls[1] {
		t.Fatal("再起動後の画像の内容が違います")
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

func decodeTestImageURL(t *testing.T, url string) []byte {
	t.Helper()
	header, encoded, ok := strings.Cut(url, ",")
	if !ok || header != "data:image/png;base64" {
		t.Fatal("想定したPNGのデータURLではありません")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestConversationHTTPLeavesPreviouslyStoredLargeImageUntouched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	history, err := conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 800, 1600))); err != nil {
		t.Fatal(err)
	}
	// 旧実装が保存していた原寸ファイルと記録を用意する。
	images, err := history.SaveImages([]types.PreparedConversationImage{{Data: data.Bytes(), MediaType: "image/png"}})
	if err != nil {
		t.Fatal(err)
	}
	old, err := json.Marshal(map[string]any{
		"version": 2,
		"records": []map[string]any{{
			"ID": "legacy", "Role": types.RoleUserPost,
			"Images": []map[string]any{{"id": images[0].MediaID, "media_type": images[0].MediaType, "size": images[0].SizeBytes}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	restarted, err := conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerConversationHTTP(mux, runtimeServices{History: restarted})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation/images/"+images[0].MediaID, nil))
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), data.Bytes()) {
		t.Fatal("既存の画像に変更が入りました", w.Code)
	}
	_, urls, err := restarted.SnapshotWithImages()
	if err != nil || !bytes.Equal(decodeTestImageURL(t, urls[images[0].MediaID]), data.Bytes()) {
		t.Fatal("既存の原寸画像が通常の応答で使えません", err)
	}
}

func TestConversationHTTPReattachesPastImageThroughGateway(t *testing.T) {
	t.Run("確定した会話", func(t *testing.T) { checkImageGateway(t, false) })
	t.Run("メモリ化で退避した会話", func(t *testing.T) { checkImageGateway(t, true) })
}

func checkImageGateway(t *testing.T, archived bool) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	path := filepath.Join(t.TempDir(), "history.json")
	history, err := conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	photo := image.NewRGBA(image.Rect(0, 0, 2, 2))
	photo.SetRGBA(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, photo); err != nil {
		t.Fatal(err)
	}
	images, err := history.SaveImages([]types.PreparedConversationImage{{Data: buf.Bytes(), MediaType: "image/png"}})
	if err != nil {
		t.Fatal(err)
	}
	id := images[0].MediaID
	wantURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	// 40分前に画像を受け取った状態から、同じ入口へ今の投稿が届くと会話が切り替わる。
	if err := history.Append(types.ConversationInput{
		ID: "photo", Role: types.RoleUserPost, Title: "画像", CreatedAt: time.Now().Add(-40 * time.Minute), Record: images[0],
		ConversationFlags: types.ConversationFlags{UserAlreadyKnows: true},
	}); err != nil {
		t.Fatal(err)
	}

	calls := make(chan map[string]any, 4)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid input", 400)
			return
		}
		calls <- payload
		var item map[string]any
		answer := "お茶にしよう。"
		requestBytes, _ := json.Marshal(payload["input"])
		if payload["previous_response_id"] == "resp-photo" {
			msg, _ := json.Marshal(map[string]any{"recipient": nil, "no_reply": true, "text": ""})
			item = map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(msg)}}}
		} else if bytes.Contains(requestBytes, []byte(wantURL)) {
			answer = "左上は赤だよ。"
		} else if strings.Contains(string(requestBytes), "さっき送った写真の左上は何色") {
			args, _ := json.Marshal(map[string]string{"image_id": id})
			item = map[string]any{"type": "function_call", "name": "read_conversation_image", "call_id": "call-photo", "arguments": string(args)}
		}
		responseID := "resp-text"
		if item != nil && item["type"] == "function_call" {
			responseID = "resp-photo"
		} else if item == nil {
			msg, _ := json.Marshal(map[string]any{"recipient": nil, "text": answer})
			item = map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(msg)}}}
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": responseID, "output": []any{item}})
	}))
	defer api.Close()

	gw, gen := gateway.New(), generation.NewStore()
	services := runtimeServices{History: history, Deliver: gw.Deliver}
	reg := buildToolRegistry(nil, services)
	flow, err := conversationflow.NewStage(conversationflow.Config{Generation: gen, Pause: playbackpause.NewStore()})
	if err != nil {
		t.Fatal(err)
	}
	brainStage, err := brain.NewStage(brain.Config{APIKey: "local", Model: "local", Endpoint: api.URL, Client: api.Client(),
		History: history, Generation: gen, Tools: reg.Definitions, Executor: execution.NewDynamic(reg.AIHandlers)})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New()
	wireGraph(g, appStages{gateway: gw.Stage(), recorder: conversationrecorder.NewStage(conversationrecorder.Config{History: history}), flow: flow, brain: brainStage})
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { cancel(); <-done; g.Close() }()
	mux := http.NewServeMux()
	registerConversationHTTP(mux, services)

	post := func(text string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]string{"text": text})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation/user", bytes.NewReader(raw)))
		if w.Code != http.StatusAccepted {
			t.Fatal(w.Code)
		}
	}
	next := func() map[string]any {
		t.Helper()
		select {
		case payload := <-calls:
			return payload
		case <-time.After(3 * time.Second):
			t.Fatal("頭脳AIの呼び出しがありません")
			return nil
		}
	}
	waitRecord := func(want string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			for _, r := range history.Snapshot() {
				if r.TextRecord().Text == want {
					return
				}
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("頭脳AIの応答が履歴にありません: %s", want)
	}
	checkPast := func(payload map[string]any) []any {
		t.Helper()
		if payload["previous_response_id"] != nil {
			t.Fatal("新しい依頼に前のレスポンスIDが混ざりました")
		}
		input := payload["input"].([]any)[0].(map[string]any)["content"].([]any)
		wire, _ := json.Marshal(input)
		if bytes.Contains(wire, []byte("data:image/")) || !bytes.Contains(wire, []byte("[添付画像: "+id+"]")) {
			t.Fatal("過去の画像は参照だけ残す必要があります")
		}
		return input
	}

	post("飲み物は何にしよう")
	first := checkPast(next())
	waitRecord("お茶にしよう。")
	_, pastCount, _ := history.ConversationSnapshot()
	if pastCount != 1 {
		t.Fatalf("会話が切り替わっていません: %d", pastCount)
	}

	question := "さっき送った写真の左上は何色だった？"
	if archived {
		// メモリ化後は画面から取得できない。依頼元が知っている正確なIDで再添付して初めて取得できる。
		if err := history.ArchivePrefix(history.Snapshot()[:1]); err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation/images/"+id, nil))
		if w.Code != http.StatusNotFound {
			t.Fatal("再添付前に退避済み画像が取得できました", w.Code)
		}
		question += " 添付画像ID: " + id
	}
	post(question)
	request := next()
	if !archived {
		second := checkPast(request)
		// 最初の履歴見出しと、画像IDで終わる確定済みの履歴は変わらない。
		firstPrefix, _ := json.Marshal(first[:2])
		secondPrefix, _ := json.Marshal(second[:2])
		if !bytes.Equal(firstPrefix, secondPrefix) || first[1].(map[string]any)["prompt_cache_breakpoint"] == nil {
			t.Fatal("画像の参照を置いた確定済み履歴の境目が安定しません")
		}
	} else {
		raw, _ := json.Marshal(request["input"])
		if bytes.Contains(raw, []byte("data:image/")) || !bytes.Contains(raw, []byte(id)) {
			t.Fatal("確認を頼まれる前に退避済み画像が入力に混ざりました")
		}
	}
	// 元の依頼のツール結果と画像で始まる別の依頼は並行し、到着順は決まらない。
	var accepted, withImage int
	for range 2 {
		payload := next()
		input := payload["input"].([]any)[0].(map[string]any)
		if payload["previous_response_id"] == "resp-photo" {
			if input["type"] != "function_call_output" || input["call_id"] != "call-photo" || input["output"] != `{"accepted":true}` {
				t.Fatal("元の依頼には受付結果だけを返します")
			}
			accepted++
			continue
		}
		if payload["previous_response_id"] != nil {
			t.Fatal("画像は新しい依頼で読む想定です")
		}
		b, _ := json.Marshal(input)
		if !bytes.Contains(b, []byte("さっき送った写真の左上は何色")) || bytes.Contains(b, []byte("添付を見て元の依頼に答えて")) {
			t.Fatal("元の依頼と添付の対応がありません")
		}
		for _, value := range input["content"].([]any) {
			part := value.(map[string]any)
			if part["type"] == "input_image" && part["image_url"] == wantURL {
				withImage++
			}
		}
	}
	if accepted != 1 || withImage != 1 {
		t.Fatal(accepted, withImage)
	}
	waitRecord("左上は赤だよ。")
	var attachments, replies, toolCalls int
	for _, r := range history.Snapshot() {
		media, isMedia := r.Record.(types.ConversationMediaRecord)
		switch {
		case r.Source == "read_conversation_image" && r.Role == types.RoleBackground && isMedia:
			attachments++
			if media != images[0] || !r.ModelShouldRespond || !r.UserAlreadyKnows || r.ModelAlreadyKnows ||
				r.Subscribable || r.RealtimeContext || r.RetainTitleOnly || r.Title != "画像" {
				t.Fatal("元の画像参照と一致しません")
			}
		case r.Role == types.RoleTool && r.Source == "read_conversation_image":
			toolCalls++
		case r.Role == types.RoleBackground && r.Source == types.BrainSource && r.TextRecord().Text != "お茶にしよう。":
			replies++
			if r.TextRecord().Text != "左上は赤だよ。" {
				t.Fatal("元の依頼が先に答えています", r.TextRecord().Text)
			}
		}
	}
	if attachments != 1 || replies != 1 || toolCalls != 1 {
		t.Fatal(attachments, replies, toolCalls)
	}
	state, err := os.ReadFile(path)
	if err != nil || bytes.Contains(state, []byte("data:image/")) || !bytes.Contains(state, []byte("read_conversation_image")) {
		t.Fatal("履歴ファイルには画像本体ではなく読み出し記録だけが必要です", err)
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation/images/"+id, nil))
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), buf.Bytes()) {
		t.Fatal("再添付後に元IDで同じ画像が取得できません", w.Code)
	}
	files, err := os.ReadDir(filepath.Join(filepath.Dir(path), "conversation-images"))
	if err != nil || len(files) != 1 || files[0].Name() != id {
		t.Fatal("再添付で元画像とは別のファイルが作られました", err)
	}
	if err := history.ArchivePrefix(history.Snapshot()); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation/images/"+id, nil))
	if w.Code != http.StatusNotFound {
		t.Fatal("参照する記録がすべて退避された後も画像が取得できました", w.Code)
	}
}
