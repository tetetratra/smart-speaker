package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/pion/webrtc/v4"
	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/schedule"
	"github.com/tetetratra/smart-speaker/internal/components/tts"
	"github.com/tetetratra/smart-speaker/internal/components/wschat"
	"github.com/tetetratra/smart-speaker/internal/features/conversation"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/localverify"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"

	opus "gopkg.in/hraban/opus.v2"
	"io"
	"net/http"
	"net/http/httptest"
	"nhooyr.io/websocket"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRealtimeConversationLocal(t *testing.T) {
	testRealtimeConversationLocal(t, false)
}

func TestReminderWakeAndReplyLocal(t *testing.T) {
	testRealtimeConversationLocal(t, true)
}

func testRealtimeConversationLocal(t *testing.T, reminder bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	backend, handler := localverify.New(ctx)
	var ttsMu sync.Mutex
	var ttsTexts []string
	progressText := "もう少し確認しているよ。"
	audioText := uuid.NewString() + " 確認できたよ。"
	progressPlayed := make(chan struct{})
	var progressOnce sync.Once
	var progressMode atomic.Bool
	var audioCalls, brainCalls atomic.Int32
	delegatedSpeech := "ホワイトボード: 買い物メモ"
	if !reminder {
		delegatedSpeech = strings.Join([]string{delegatedSpeech, "牛乳と卵", "帰宅後に確認する"}, "\n")
	}
	historyPath := filepath.Join(t.TempDir(), "conversation-history.json")
	var checkSaved atomic.Bool
	verifySaved := func() {
		t.Helper()
		raw, err := os.ReadFile(historyPath)
		if err != nil {
			t.Errorf("応答依頼時に会話履歴を読めません: %v", err)
			return
		}
		var saved struct {
			Records []struct {
				Input types.ConversationInput `json:"input"`
			}
		}
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Errorf("会話履歴を解析できません: %v", err)
			return
		}
		for _, record := range saved.Records {
			if record.Input.Role == "user" && record.Input.TextRecord().Text == delegatedSpeech {
				return
			}
		}
		t.Error("応答を依頼する前に書き起こしが履歴に保存されていません")
	}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/decisions" && checkSaved.Load() {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			r.Body = io.NopCloser(strings.NewReader(string(raw)))
			var request struct {
				Input []struct{ Content []struct{ Text string } }
			}
			if err := json.Unmarshal(raw, &request); err != nil {
				t.Error(err)
				return
			}
			if len(request.Input) != 1 || len(request.Input[0].Content) != 1 ||
				!strings.HasSuffix(request.Input[0].Content[0].Text, "\nuser: "+delegatedSpeech) {
				t.Error("判断AIへ分割発話の完全な本文が届いていません")
			}
		}
		if r.URL.Path == "/responses" {
			brainCalls.Add(1)
			if checkSaved.Load() {
				verifySaved()
				// ツール実行前の頭脳AIにも、保存された分割発話の全文が届く。
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				r.Body = io.NopCloser(strings.NewReader(string(raw)))
				var request struct {
					Input    []struct{ Content []struct{ Text string } }
					Previous string `json:"previous_response_id"`
				}
				if err := json.Unmarshal(raw, &request); err != nil {
					t.Error(err)
					return
				}
				if request.Previous == "" {
					var prompt strings.Builder
					for _, input := range request.Input {
						for _, content := range input.Content {
							prompt.WriteString(content.Text)
						}
					}
					if !strings.Contains(prompt.String(), delegatedSpeech) || strings.Contains(prompt.String(), "遅れて届いた失敗区間") {
						t.Error("頭脳AIへの履歴・依頼に分割発話の全文がないか、失敗区間が残っています")
					}
				}
			}
		}
		if r.URL.Path == "/responses" && progressMode.Load() {
			var payload struct {
				Tools    []struct{ Name string }
				Previous string `json:"previous_response_id"`
				Input    []json.RawMessage
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
				return
			}
			found := false
			for _, tool := range payload.Tools {
				found = found || tool.Name == "speak_progress"
				if tool.Name == "send_text" {
					t.Error("旧ツールが残っています")
				}
			}
			if !found {
				t.Error("途中発話ツールがありません")
			}
			switch audioCalls.Add(1) {
			case 1:
				args, _ := json.Marshal(map[string]string{"text": progressText})
				writeJSON(w, http.StatusOK, map[string]any{"id": "progress-response", "output": []any{map[string]any{"type": "function_call", "call_id": "progress-once", "name": "speak_progress", "arguments": string(args)}}})
			case 2:
				if payload.Previous != "progress-response" || len(payload.Input) != 1 || !strings.Contains(string(payload.Input[0]), "progress-once") {
					t.Error("同じ応答の続きを要求していません")
				}
				// 最終回答を返す前に途中発話が音声合成へ到達することを要求する。
				select {
				case <-progressPlayed:
				case <-ctx.Done():
					t.Error("最終回答前に途中発話が届きませんでした")
					return
				}
				reply, _ := json.Marshal(map[string]any{"recipient": nil, "text": audioText, "no_reply": false, "reference": "", "follow_up_on_silence": false})
				writeJSON(w, http.StatusOK, map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": string(reply)}}}}})
			default:
				t.Error("不要な頭脳AI再呼び出し")
				w.WriteHeader(http.StatusBadRequest)
			}
			return
		}
		if r.URL.Path == "/tts" {
			raw, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			r.Body = io.NopCloser(strings.NewReader(string(raw)))
			var payload struct{ Text string }
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Error(err)
				return
			}
			if strings.Contains(payload.Text, "確認してみるね") {
				verifySaved()
			}
			ttsMu.Lock()
			ttsTexts = append(ttsTexts, payload.Text)
			if strings.Contains(payload.Text, progressText) {
				progressOnce.Do(func() { close(progressPlayed) })
			}
			ttsMu.Unlock()
		}
		handler.ServeHTTP(w, r)
	}))
	defer fake.Close()
	cfg := app.Config{APIKey: "local", DecisionEndpoint: fake.URL + "/decisions", RealtimeEndpoint: strings.Replace(fake.URL, "http", "ws", 1) + "/realtime", Memory: app.MemoryConfig{Model: "local"},
		Brain:                   app.BrainConfig{Endpoint: fake.URL + "/responses", Model: "local"},
		ConversationHistoryPath: historyPath}
	memoryStore, err := memory.NewStore(filepath.Join(t.TempDir(), "memory.json"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	ttsSelector, err := tts.NewSelector(tts.Config{Providers: []tts.ProviderConfig{{ID: "local", URL: fake.URL + "/tts"}}})
	if err != nil {
		t.Fatal(err)
	}
	history, err := conversationhistory.NewStore(cfg.ConversationHistoryPath)
	if err != nil {
		t.Fatal(err)
	}
	services := runtimeServices{TTS: ttsSelector, Gateway: gateway.New(), History: history}
	conversation.RegisterHTTP(mux, &conversation.Service{History: history, Deliver: services.Gateway.Deliver})
	screens := screenupdates.Config{}
	if reminder {
		services.WakeMode, err = wakemode.NewStore(filepath.Join(t.TempDir(), "wake.json"), wakemode.Settings{ConversationTimeout: 3 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		services.Deliver = services.Gateway.Deliver
		services.Schedules, err = schedules.New(filepath.Join(t.TempDir(), "schedules.json"), func(ctx context.Context, delivery schedules.Delivery) error {
			return services.Runner.Run(ctx, delivery.ID, delivery.ActionID, delivery.Event, true)
		})
		if err != nil {
			t.Fatal(err)
		}
		services.ScheduleStage = schedule.New(services.Schedules)
		services.Actions = fixtureActionRuntime(t, services.Deliver)
		services.Tools = buildToolRegistry(memoryStore, services)
		executor := execution.NewDynamic(services.Tools.Handlers)
		services.Runner = script.New(executor.Execute, services.ScheduleStage.Deliver).WithActions(services.Schedules.ResolveAction)
		schedules.RegisterHTTP(mux, services.Schedules, nil)
		wakemode.RegisterHTTP(mux, services.WakeMode)
		screens.Settings = append(screens.Settings, services.WakeMode.ScreenSetting(nil))
	}
	chat := wschat.NewStage(mux, nil, nil, "", screens, nil)
	// 初期化済みのサービスへ接続する。chatはRun中に接続ハンドラが使うcontextを用意する。
	chatReady := make(chan struct{})
	chatRun := chat.Run
	chat.Run = func(ctx context.Context) {
		chatRun(ctx)
		close(chatReady)
	}
	stages, err := buildStages(cfg, chat, memoryStore, services)
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New()
	wireGraph(g, stages)
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { cancel(); <-done; g.Close() }()
	select {
	case <-chatReady:
	case <-ctx.Done():
		t.Fatal("画面連携の初期化が完了しません")
	}
	server := httptest.NewServer(mux)
	defer server.Close()
	postJSON := func(method, path, body string, want int) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		if resp.StatusCode != want {
			t.Fatalf("%s %s: status=%d", method, path, resp.StatusCode)
		}
		return resp
	}
	if reminder {
		postJSON(http.MethodPut, "/api/wake-mode", `{"required":true}`, http.StatusOK)
	}
	browser, _, err := websocket.Dial(ctx, strings.Replace(server.URL, "http", "ws", 1)+"/ws/chat", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close(websocket.StatusNormalClosure, "")
	// ブラウザと同じOpus 2チャンネルで接続し、実際のRTP音声を受け取る。
	peer, err := webrtc.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	connected := make(chan struct{})
	var connectedOnce sync.Once
	peer.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateConnected {
			connectedOnce.Do(func() { close(connected) })
		}
	})
	track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2}, "mic", "browser")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = peer.AddTrack(track); err != nil {
		t.Fatal(err)
	}
	packets := make(chan time.Time, 1000)
	audioErrors := make(chan error, 1)
	peer.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		decoder, err := opus.NewDecoder(48000, 2)
		if err != nil {
			audioErrors <- err
			return
		}
		for {
			packet, _, err := remote.ReadRTP()
			if err != nil {
				return
			}
			if _, err = decoder.Decode(packet.Payload, make([]int16, 1920)); err != nil {
				audioErrors <- err
				return
			}
			packets <- time.Now()
		}
	})
	offer, err := peer.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	gathered := webrtc.GatheringCompletePromise(peer)
	if err = peer.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	select {
	case <-gathered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	rawOffer, _ := json.Marshal(map[string]any{"type": "webrtc.offer", "sdp": peer.LocalDescription().SDP})
	if err = browser.Write(ctx, websocket.MessageText, rawOffer); err != nil {
		t.Fatal(err)
	}
	messages := make(chan map[string]any, 1000)
	wakeMessages := make(chan map[string]any, 10)
	readErrors := make(chan error, 1)
	go func() {
		var pendingICE []webrtc.ICECandidateInit
		for {
			_, raw, err := browser.Read(ctx)
			if err != nil {
				readErrors <- err
				return
			}
			var m map[string]any
			if err = json.Unmarshal(raw, &m); err != nil {
				readErrors <- err
				return
			}
			switch m["type"] {
			case "webrtc.answer":
				if err = peer.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: m["sdp"].(string)}); err != nil {
					readErrors <- err
					return
				}
				for _, ice := range pendingICE {
					if err = peer.AddICECandidate(ice); err != nil {
						readErrors <- err
						return
					}
				}
				pendingICE = nil
			case "webrtc.ice":
				raw, _ := json.Marshal(m["candidate"])
				var ice webrtc.ICECandidateInit
				if err = json.Unmarshal(raw, &ice); err != nil {
					readErrors <- err
					return
				}
				if peer.RemoteDescription() == nil {
					pendingICE = append(pendingICE, ice)
					continue
				}
				if err = peer.AddICECandidate(ice); err != nil {
					readErrors <- err
					return
				}
			case "wake_mode":
				wakeMessages <- m
			case "audio_frame":
				readErrors <- fmt.Errorf("WebSocketで音声データが送られた")
				return
			default:
				messages <- m
			}
		}
	}()
	read := func() map[string]any {
		t.Helper()
		select {
		case m := <-messages:
			return m
		case err := <-readErrors:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return nil
	}
	readWake := func(awake bool) {
		t.Helper()
		for {
			select {
			case m := <-wakeMessages:
				if m["required"] == true && m["awake"] == awake {
					return
				}
			case <-ctx.Done():
				t.Fatalf("半覚醒=%t の通知が届きません: %v", awake, ctx.Err())
			}
		}
	}
	if reminder {
		readWake(false)
	}
	for {
		m := read()
		if m["type"] == "realtime_status" && m["status"] == "connected" {
			break
		}
	}
	select {
	case <-connected:
	case err := <-readErrors:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("WebRTC接続が成立しなかった")
	}
	if reminder {
		action := scheduledFixture(t, services.Actions, "reminder_fixture", "半覚醒の確認", `remind({text:'休憩の時間だと伝えて'});`)
		resp := postJSON(http.MethodPost, "/api/schedules", `{"action_id":"`+action.ID+`","trigger":{"after_seconds":3600}}`, http.StatusCreated)
		var created struct{ Schedule schedules.Schedule }
		if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
			t.Fatal(err)
		}
		postJSON(http.MethodPost, "/api/schedules/"+created.Schedule.ID+"/test", `{}`, http.StatusOK)
		readWake(true)
		for {
			if m := read(); m["type"] == "playback_progress" && m["text"] != "" {
				break
			}
		}
		select {
		case <-packets:
		case err := <-audioErrors:
			t.Fatal(err)
		case <-ctx.Done():
			t.Fatal("リマインダーの音声が届きません")
		}
		t.Log("画面と同じAPIでスケジュールを登録・即時実行し、半覚醒のWebSocket通知とWebRTC音声を確認")
	}
	brainBeforeVoice := brainCalls.Load()
	started := time.Now()
	if err = backend.Say("最初の会話"); err != nil {
		t.Fatal(err)
	}
	var firstGeneration float64
	for {
		m := read()
		if m["type"] == "playback_progress" && m["text"] != "" {
			firstGeneration = m["generation_id"].(float64)
			break
		}
	}
	select {
	case <-packets:
	case err := <-audioErrors:
		t.Fatal(err)
	case err := <-readErrors:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("WebRTC音声が届かなかった")
	}
	var first time.Time
	select {
	case first = <-packets:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	last := first
	for i := 0; i < 9; i++ {
		select {
		case last = <-packets:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if last.Sub(first) < 100*time.Millisecond {
		t.Fatalf("音声が一括送信された: %v", last.Sub(first))
	}
	t.Logf("WebRTCのOpus音声を復号し、10パケットの到着間隔 %v を確認", last.Sub(first))
	if n := backend.VoiceRequests(); n != 1 || brainCalls.Load() != brainBeforeVoice {
		t.Fatalf("通常応答でRealtime %d回、頭脳AI %d回", n, brainCalls.Load()-brainBeforeVoice)
	}
	t.Logf("最初の発話→文章分割→VOICEVOX互換API→世代%vの音声送信を確認（偽APIで開始から%v）", firstGeneration, first.Sub(started).Round(time.Millisecond))
	if !reminder {
		if err = backend.Say("相槌: うん"); err != nil {
			t.Fatal(err)
		}
		found := false
		for !found {
			m := read()
			if m["type"] == "playback_stop" && m["generation_id"] != firstGeneration {
				t.Fatal("相槌が進行中の返答を取り消した")
			}
			if m["type"] == "conversation_records" {
				for _, record := range m["records"].([]any) {
					r := record.(map[string]any)
					found = found || r["role"] == "user" && r["text"] == "相槌: うん"
				}
			}
		}
		if n := backend.VoiceRequests(); n != 2 || brainCalls.Load() != brainBeforeVoice {
			t.Fatal("相槌に追加のモデル呼び出しが発生した")
		}
	}
	if err = backend.Say("割り込み後の会話"); err != nil {
		t.Fatal(err)
	}
	stopped := false
	for {
		m := read()
		if m["type"] == "playback_stop" && m["generation_id"] == firstGeneration+1 {
			stopped = true
		}
		if m["type"] == "playback_progress" {
			gen := m["generation_id"].(float64)
			if stopped && gen < firstGeneration+1 {
				t.Fatal("停止通知後に旧世代音声を送信した", m)
			}
			if gen == firstGeneration+1 && m["text"] != "" {
				break
			}
		}
	}
	if !stopped {
		t.Fatal("再生停止通知が届かなかった")
	}
	t.Logf("割り込み→世代更新・再生停止→履歴補正→世代%vの音声送信を確認", firstGeneration+1)

	// 頭脳AIに任せる依頼は、会話AIの一次応答に続けて、頭脳AIがツールを呼んで用意した内容を伝える。
	checkSaved.Store(true)
	if reminder {
		err = backend.Say(delegatedSpeech)
	} else {
		err = sendSegmentedFixture(backend)
	}
	if err != nil {
		t.Fatal(err)
	}
	var firstSpoken, whiteboard, answered bool
	for !whiteboard || !answered {
		m := read()
		switch m["type"] {
		case "conversation_records":
			for _, record := range m["records"].([]any) {
				r := record.(map[string]any)
				if r["role"] == "tool" && strings.Contains(fmt.Sprint(r), "set_whiteboard") {
					whiteboard = true
				}
				if !reminder && r["role"] == types.RoleUser {
					if text, _ := r["text"].(string); (strings.Contains(text, "買い物メモ") || strings.Contains(text, "牛乳と卵") || strings.Contains(text, "帰宅後に確認する") || strings.Contains(text, "遅れて届いた失敗区間")) && text != delegatedSpeech {
						t.Fatalf("分割発話または失敗区間が単独の発話として配信された: %q", text)
					}
				}
			}
		case "playback_progress":
			if strings.Contains(fmt.Sprint(m["text"]), "確認してみるね") {
				firstSpoken = true
			}
			if strings.Contains(fmt.Sprint(m["text"]), "ホワイトボードに書いたよ") {
				if !firstSpoken {
					t.Fatal("一次応答より先に答えを読み上げた")
				}
				answered = true
			}
		}
	}
	checkSaved.Store(false)
	// 画面と同じ会話履歴 API に、判断AIの選んだ medium が保存・配信される。
	historyResponse := postJSON(http.MethodGet, "/api/conversation?since=0001-01-01T00:00:00Z", "", http.StatusOK)
	var historyResult struct {
		Records []struct{ Source, Role, Title, Text string }
	}
	if err := json.NewDecoder(historyResponse.Body).Decode(&historyResult); err != nil {
		t.Fatal(err)
	}
	if !reminder {
		var matches int
		for _, row := range historyResult.Records {
			if row.Role == types.RoleUser && (strings.Contains(row.Text, "買い物メモ") || strings.Contains(row.Text, "牛乳と卵") || strings.Contains(row.Text, "帰宅後に確認する") || strings.Contains(row.Text, "遅れて届いた失敗区間")) {
				if row.Text != delegatedSpeech {
					t.Fatalf("分割・失敗した区間が別発話として残った: %q", row.Text)
				}
				matches++
			}
		}
		if matches != 1 {
			t.Fatalf("分割発話の保存数=%d want=1", matches)
		}
		t.Log("確定が遅れた発話・部分失敗・重複完了通知を、WebSocketから判断・履歴・頭脳AI・TTSまで通し、全文を1発話として処理")
	}
	foundTier := false
	for i := len(historyResult.Records) - 1; i >= 0; i-- {
		record := historyResult.Records[i]
		if record.Source == types.BrainSource && record.Role == types.RoleAgentReply && strings.Contains(record.Text, "ホワイトボードに書いたよ") {
			if record.Title != "brain (medium)" {
				t.Fatal(record.Title)
			}
			foundTier = true
			break
		}
	}
	if !foundTier {
		t.Fatal("会話履歴APIに頭脳AIの難易度付き返答がありません")
	}
	ttsMu.Lock()
	synthesized := strings.Join(ttsTexts, "")
	ttsMu.Unlock()
	if !strings.Contains(synthesized, "ホワイトボードに書いたよ。") || strings.Contains(synthesized, "会話AIだけが参照する補足") {
		t.Fatalf("頭脳AIの本文だけをTTSへ渡す必要があります: %q", synthesized)
	}
	wantVoice := 3
	if !reminder {
		wantVoice++ // 通常応答、相槌、割り込み、委譲の4発話。
	}
	if n := backend.VoiceRequests(); n != wantVoice || brainCalls.Load()-brainBeforeVoice != 2 {
		t.Fatalf("音声の発話%d回にRealtime %d回、頭脳AI %d回。頭脳AIは委譲後のツール前後の2呼び出しだけ", wantVoice, n, brainCalls.Load()-brainBeforeVoice)
	}
	t.Logf("音声の発話%d回にRealtime %d回。通常応答と相槌は委譲せず、1件の委譲先がset_whiteboardを実行し一次応答のあとに結果を伝えた", wantVoice, wantVoice)
	if reminder {
		readWake(false)
		t.Log("リマインダーの後の発話を受け付け、会話が途切れるとまどろみに戻る通知を確認")
		return
	}

	// 画像は先に画面と同じ経路で保存し、その場では発話も頭脳AIの呼び出しもしない。
	brainBeforeImage := brainCalls.Load()
	postJSON(http.MethodPost, "/api/conversation/user", `{"images":["data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVR4nGNgYGAAAAAEAAH2FzhVAAAAAElFTkSuQmCC"],"model_should_respond":false}`, http.StatusAccepted)
	saved := false
	for !saved {
		m := read()
		if m["type"] != "conversation_records" {
			continue
		}
		for _, record := range m["records"].([]any) {
			r := record.(map[string]any)
			if payload, _ := r["record"].(map[string]any); r["role"] == "user_post" && payload["kind"] == "media" && payload["mediaId"] != "" {
				saved = true
			}
		}
	}
	if brainCalls.Load() != brainBeforeImage || backend.VoiceRequests() != wantVoice {
		t.Fatal("画像の保存だけで応答を要求しました")
	}
	// 偽モデルの委譲結果を起点に、元の音声依頼と保存画像を頭脳AIへつなぐ配線を確認する。
	const imageQuestion = "さっき送った画像について詳しく教えて"
	if err = backend.Say(imageQuestion); err != nil {
		t.Fatal(err)
	}
	var questionSaved, checking, imageReply bool
	for !questionSaved || !imageReply {
		m := read()
		switch m["type"] {
		case "conversation_records":
			for _, record := range m["records"].([]any) {
				r := record.(map[string]any)
				questionSaved = questionSaved || r["role"] == "user" && r["text"] == imageQuestion
			}
		case "playback_progress":
			text, _ := m["text"].(string)
			checking = checking || strings.Contains(text, "画像を確認するね")
			if strings.Contains(text, "画像1枚を受け取りました") {
				if !checking {
					t.Fatal("一次応答より先に画像を使った回答を読み上げました")
				}
				imageReply = true
			}
		}
	}
	if backend.VoiceRequests() != wantVoice+1 || brainCalls.Load() != brainBeforeImage+1 {
		t.Fatal("画像についての発話を1回のRealtime応答から1回だけ頭脳AIに引き継ぐ必要があります")
	}
	t.Log("先に保存した画像についての発話を引き継ぎ、一次応答の後に保存画像を受け取った頭脳AIの回答を確認（偽API）")

	progressMode.Store(true)
	postJSON(http.MethodPost, "/api/conversation/user", `{"text":"時間のかかる調査をお願いします"}`, http.StatusAccepted)
	var audioSegment string
	var audioGeneration any
	for {
		m := read()
		if m["type"] != "playback_progress" {
			continue
		}
		if m["text"] == audioText {
			if audioSegment != "" && m["segment_id"] != audioSegment {
				t.Fatal("同じ本文を別の区切りとして再送しました")
			}
			audioSegment, audioGeneration = m["segment_id"].(string), m["generation_id"]
		}
		if audioSegment != "" && m["generation_id"] == audioGeneration && m["end"] == true {
			break
		}
	}
	ttsMu.Lock()
	synthesized = strings.Join(ttsTexts, "")
	ttsMu.Unlock()
	if strings.Count(synthesized, progressText) != 1 || strings.Count(synthesized, audioText) != 1 || strings.Index(synthesized, progressText) > strings.Index(synthesized, audioText) || audioCalls.Load() != 2 {
		t.Fatal("途中の一言、最終回答の順にそれぞれ1回だけ再生する必要があります")
	}
	var toolRecords int
	for _, record := range history.Snapshot() {
		if record.Role == "tool" && record.Source == "speak_progress" {
			toolRecords++
			if !strings.HasSuffix(record.ID, "/progress-once") || !strings.Contains(record.TextRecord().Text, `{"accepted":true}`) {
				t.Fatal("途中発話の実行記録が不正")
			}
		}
	}
	if toolRecords != 1 {
		t.Fatalf("途中発話の実行記録 = %d 件", toolRecords)
	}
	t.Log("文字入力から、途中の一言が最終回答前にTTSへ届き、その後通常の回答をWebRTCで送出")
}

// #659: 発話区間をまたいで遅れて届く文字起こし、部分失敗、再送を組み合わせる。
// 既存の一連の実機相当テスト（相槌・割り込み・委譲・次の発話）にこの条件を加える。
func sendSegmentedFixture(backend *localverify.Backend) error {
	var events []map[string]any
	add := func(kind, id, text string) {
		event := map[string]any{"type": kind, "item_id": id}
		if text != "" {
			event["transcript"] = text
		}
		if kind == "conversation.item.input_audio_transcription.failed" {
			event["error"] = map[string]string{"code": "fixture_failure", "message": "fixture failure"}
		}
		events = append(events, event)
	}
	start := func(id string) { add("input_audio_buffer.speech_started", id, "") }
	stop := func(id string) { add("input_audio_buffer.speech_stopped", id, "") }
	commit := func(id string) { add("input_audio_buffer.committed", id, "") }
	completed := func(id, text string) { add("conversation.item.input_audio_transcription.completed", id, text) }
	start("long-first")
	stop("long-first")
	start("long-failed")
	commit("long-first") // 後続の開始後に先頭の確定
	stop("long-failed")
	commit("long-failed")
	start("long-middle")
	stop("long-middle")
	commit("long-middle")
	start("long-last")
	stop("long-last")
	commit("long-last")
	completed("long-last", "帰宅後に確認する")
	completed("long-middle", "牛乳と卵")
	add("conversation.item.input_audio_transcription.failed", "long-failed", "")
	completed("long-failed", "遅れて届いた失敗区間")
	completed("long-first", "ホワイトボード: 買い物メモ")
	completed("long-middle", "牛乳と卵") // 重複
	return backend.RealtimeEvents(events...)
}
