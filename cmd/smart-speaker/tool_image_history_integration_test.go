package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/wschat"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/features/screencapture"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/features/whiteboard"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

// 実際の画面共有WebSocket、投稿HTTP、頭脳AI、記録係から画像の取得と再送抑制を確認する。
func TestCaptureToolImageHistoryThroughHTTPAndWebSocket(t *testing.T) {
	for _, tc := range []struct{ tool, prefix, question, userAgent string }{
		{"capture_screen", "screen_capture", "現在の画面を確認して", "Mozilla/5.0 (iPhone; CPU iPhone OS 27_0 like Mac OS X) AppleWebKit/605.1.15 Version/27.0 Mobile/15E148 Safari/604.1"},
		{"capture_camera", "camera_capture", "カメラで手元を確認して", "Mozilla/5.0 Chrome/140.0 Safari/537.36"},
	} {
		t.Run(tc.tool, func(t *testing.T) { captureImageHistory(t, tc.tool, tc.prefix, tc.question, tc.userAgent) })
	}
}
func captureImageHistory(t *testing.T, tool, prefix, question, userAgent string) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "history.json")
	history, err := conversationhistory.NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	capture := screencapture.NewStore()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 16, 8)), nil); err != nil {
		t.Fatal(err)
	}
	url := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	calls := make(chan map[string]any, 4)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid", 400)
			return
		}
		calls <- payload
		raw, _ := json.Marshal(payload["input"])
		if payload["previous_response_id"] == nil && bytes.Contains(raw, []byte(question)) && !bytes.Contains(raw, []byte("添付画像:")) {
			writeJSON(w, 200, map[string]any{"id": "capture-first", "output": []any{map[string]any{"type": "function_call", "call_id": "capture", "name": tool, "arguments": "{}"}}})
			return
		}
		if payload["previous_response_id"] == "capture-first" {
			parts := payload["input"].([]any)[0].(map[string]any)["output"].([]any)
			text := parts[0].(map[string]any)["text"].(string)
			_, path, ok := strings.Cut(text, "表示用URL: ")
			if !ok || !strings.HasPrefix(path, types.ConversationImagePathPrefix) {
				t.Error("画面取得結果に表示用URLがありません")
				http.Error(w, "missing image URL", 400)
				return
			}
			args, _ := json.Marshal(map[string]any{"blocks": []any{map[string]any{"type": "image", "image_url": path, "alt_text": "取得画面"}}})
			writeJSON(w, 200, map[string]any{"id": "capture-board", "output": []any{map[string]any{"type": "function_call", "call_id": "board", "name": "set_whiteboard", "arguments": string(args)}}})
			return
		}
		answer := "確認できたよ。"
		if payload["previous_response_id"] == nil {
			answer = "続きだよ。"
		}
		msg, _ := json.Marshal(map[string]any{"recipient": nil, "text": answer})
		writeJSON(w, 200, map[string]any{"id": "answer", "output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(msg)}}}}})
	}))
	defer api.Close()
	gw, gen := gateway.New(), generation.NewStore()
	board, err := whiteboard.NewStore(filepath.Join(t.TempDir(), "board.json"), whiteboard.WhiteboardTarget)
	if err != nil {
		t.Fatal(err)
	}
	services := runtimeServices{History: history, Deliver: gw.Deliver, ScreenCapture: capture, Whiteboard: board}
	reg := buildToolRegistry(nil, services)
	flow, err := conversationflow.NewStage(conversationflow.Config{Generation: gen, Pause: playbackpause.NewStore()})
	if err != nil {
		t.Fatal(err)
	}
	brainStage, err := brain.NewStage(brain.Config{APIKey: "local", Model: "local", Endpoint: api.URL, Client: api.Client(), History: history, Generation: gen, Tools: reg.Definitions, Executor: execution.NewDynamic(reg.AIHandlers)})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	registerConversationHTTP(mux, services)
	chat := wschat.NewStage(mux, nil, nil, "", screenupdates.Config{Settings: []screenupdates.Setting{board.ScreenSetting()}}, capture)
	g := graph.New()
	wireGraph(g, appStages{gateway: gw.Stage(), recorder: conversationrecorder.NewStage(conversationrecorder.Config{History: history}), flow: flow, brain: brainStage, chat: chat})
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { cancel(); <-done; g.Close() }()
	server := httptest.NewServer(mux)
	defer server.Close()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/chat", &websocket.DialOptions{HTTPHeader: http.Header{"User-Agent": {userAgent}, "Origin": {server.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	readType := func(kind string) map[string]any {
		t.Helper()
		for {
			var msg map[string]any
			if err := wsjson.Read(ctx, conn, &msg); err != nil {
				t.Fatal(err)
			}
			if msg["type"] == kind {
				return msg
			}
		}
	}
	send := func(msg map[string]any) {
		t.Helper()
		if err := wsjson.Write(ctx, conn, msg); err != nil {
			t.Fatal(err)
		}
	}
	send(map[string]any{"type": prefix + "_permission", "enabled": true})
	if got := readType(prefix + "_status"); got["enabled"] != true {
		t.Fatal(got)
	}
	post := func(text string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]string{"text": text})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/conversation/user", bytes.NewReader(raw)))
		if w.Code != http.StatusAccepted {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	next := func() map[string]any {
		t.Helper()
		select {
		case payload := <-calls:
			return payload
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return nil
		}
	}
	post(question)
	next()
	request := readType(prefix + "_request")
	send(map[string]any{"type": prefix + "_result", "request_id": request["request_id"], "image": url})
	result := next()
	output := result["input"].([]any)[0].(map[string]any)["output"].([]any)
	if result["previous_response_id"] != "capture-first" || output[1].(map[string]any)["image_url"] != url {
		t.Fatal("取得した画像を同じ依頼へ渡していない")
	}
	boardReply := next()
	if boardReply["previous_response_id"] != "capture-board" || boardReply["input"].([]any)[0].(map[string]any)["output"] != "{}" {
		t.Fatal("取得画像のホワイトボード更新に失敗", boardReply)
	}
	var boardPayload []byte
	for {
		boardPayload, _ = json.Marshal(readType("whiteboard")["blocks"])
		if bytes.Contains(boardPayload, []byte(types.ConversationImagePathPrefix)) {
			break
		}
	}
	waitRecord := func(want string) types.ConversationMediaRecord {
		t.Helper()
		for ctx.Err() == nil {
			var img types.ConversationMediaRecord
			var found bool
			for _, r := range history.Snapshot() {
				if m, ok := r.Record.(types.ConversationMediaRecord); ok && r.Source == tool {
					if r.Role != types.RoleTool || !r.ModelAlreadyKnows || !r.RetainTitleOnly || r.UserAlreadyKnows || r.ModelShouldRespond {
						t.Fatal(r)
					}
					img = m
				}
				if r.TextRecord().Text == want {
					found = true
				}
			}
			if found && img.MediaID != "" {
				return img
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("履歴に画像と返答が保存されていない")
		return types.ConversationMediaRecord{}
	}
	media := waitRecord("確認できたよ。")
	if !bytes.Contains(boardPayload, []byte(media.ImagePath())) || bytes.Contains(boardPayload, []byte("data:image/")) {
		t.Fatal("既存WebSocketに画像参照が届かない", string(boardPayload))
	}
	if !strings.Contains(output[0].(map[string]any)["text"].(string), media.MediaID) || !strings.Contains(output[0].(map[string]any)["text"].(string), media.ImagePath()) {
		t.Fatal("画像IDがAIへの結果にない")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation?since=1970-01-01T00:00:00Z", nil))
	if w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(media.MediaID)) || bytes.Contains(w.Body.Bytes(), []byte("data:image/")) {
		t.Fatal("履歴APIに画像参照がない")
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/conversation/images/"+media.MediaID, nil))
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), buf.Bytes()) {
		t.Fatal("画像表示APIから元のJPEGを取得できない", w.Code)
	}
	for _, path := range []string{"/api/conversation/images/00000000-0000-4000-8000-000000000000", "/api/conversation/images/invalid"} {
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("存在しない画像は404: %s: %d", path, w.Code)
		}
	}
	post("続きについて教えて")
	follow := next()
	wire, _ := json.Marshal(follow["input"])
	if bytes.Contains(wire, []byte("data:image/")) || !bytes.Contains(wire, []byte(media.MediaID)) {
		t.Fatal("後続依頼に画像が再送されたかIDが消えた")
	}
	waitRecord("続きだよ。")
	files, err := os.ReadDir(filepath.Join(filepath.Dir(path), "conversation-images"))
	if err != nil || len(files) != 1 || files[0].Name() != media.MediaID {
		t.Fatal("画像ファイルが重複している", err)
	}
	disk, err := os.ReadFile(path)
	if err != nil || bytes.Contains(disk, []byte("data:image/")) {
		t.Fatal("画像本体が履歴JSONに入った", err)
	}
}
