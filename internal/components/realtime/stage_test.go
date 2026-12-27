package realtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/decision"
	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
	"net/http"
	"net/http/httptest"
	"nhooyr.io/websocket"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// rig は、偽の Realtime API サーバーと記録係（conversationrecorder）をつないで、文字起こしと応答生成の2つのコンポーネントを動かす。
// 会話の流れ（conversationflow）の代わりに、応答を求めない記録だけを応答生成側へ渡し、utterance では応答依頼を送る。
type rig struct {
	managerQueue   *eventqueue.Queue[types.Event]
	gen            *generation.Store
	marks          int
	connections    chan *websocket.Conn
	t              *testing.T
	ctx            context.Context
	node           *graph.Stage
	conn           *websocket.Conn
	commands       chan map[string]any
	events         chan types.Event
	history        *conversationhistory.Store
	lastItem       string
	decisionInputs chan string
}

func newRig(t *testing.T, options ...func(*Config)) *rig {
	return createRig(t, "", nil, options...)
}
func newTestHistory(t *testing.T) *conversationhistory.Store {
	t.Helper()
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "conversation_history.json"))
	if err != nil {
		t.Fatal(err)
	}
	return history
}

// fixedSpeechGate treats the fake frames in transport tests as speech; cold gating is tested with the actual model separately.
type fixedSpeechGate struct{ open bool }

func (g *fixedSpeechGate) Waiting() bool { return !g.open }
func (g *fixedSpeechGate) Reset()        { g.open = false }
func (g *fixedSpeechGate) Input(p []byte, _ time.Time, _ time.Duration) []byte {
	g.open = true
	return p
}
func (*fixedSpeechGate) Extend(time.Time, time.Duration)   {}
func (*fixedSpeechGate) Expire(time.Time, bool, bool) bool { return false }

func createRig(t *testing.T, initialText string, inbound <-chan types.ConversationInput, options ...func(*Config)) *rig {
	return createRigWithStages(t, initialText, inbound, NewStages, options...)
}

func newRigWithSpeech(t *testing.T, options ...func(*Config)) *rig {
	return createRigWithStages(t, "", nil, newSpeechStages, options...)
}

func newSpeechStages(cfg Config) (Stages, error) {
	return newStages(cfg, func() (audioGate, error) { return &fixedSpeechGate{}, nil })
}

func createRigWithStages(t *testing.T, initialText string, inbound <-chan types.ConversationInput, newStages func(Config) (Stages, error), options ...func(*Config)) *rig {
	t.Helper()
	// 記録係（conversationrecorder）のゴルーチンは停止の直後まで保存しうるため、t.TempDirの厳密な後片付けを避ける。まれに一時ディレクトリが残っても構わない。
	dir, err := os.MkdirTemp("", "realtime-rig")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	history, err := conversationhistory.NewStore(filepath.Join(dir, "conversation_history.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, ctx: ctx, decisionInputs: make(chan string, 20), commands: make(chan map[string]any, 100), events: make(chan types.Event, 100), history: history}
	connected := make(chan *websocket.Conn, 1)
	r.connections = connected
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		c, err := websocket.Accept(w, req, nil)
		if err != nil {
			return
		}
		defer c.Close(websocket.StatusNormalClosure, "")
		connected <- c
		for {
			_, raw, err := c.Read(ctx)
			if err != nil {
				return
			}
			var msg map[string]any
			if json.Unmarshal(raw, &msg) != nil {
				return
			}
			select {
			case r.commands <- msg:
			case <-ctx.Done():
				return
			}
		}
	}))
	t.Cleanup(server.Close)
	judge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var p map[string]any
		json.NewDecoder(req.Body).Decode(&p)
		b, _ := json.Marshal(p["input"])
		route := "respond"
		phrase := "respond__hello"
		if strings.Contains(string(b), "前の会話を覚えて") {
			route, phrase = "high", "delegate__check_request"
		}
		choice := phrase
		if isRouteQuestion(p) {
			r.decisionInputs <- string(b)
			choice = route
		} else {
			// 直近の定型文が候補から外れた場合も、提示された候補の中から選ぶ。
			choices := p["questions"].([]any)[0].(map[string]any)["choices"].([]any)
			choice = choices[0].(map[string]any)["value"].(string)
			for _, candidate := range choices {
				if candidate.(map[string]any)["value"] == phrase {
					choice = phrase
					break
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]any{{"name": "turn", "type": "choice", "choice": choice}}})
	}))
	t.Cleanup(judge.Close)
	cfg := Config{History: history, Decision: decision.Client{APIKey: "fixture", Endpoint: judge.URL}, APIKey: "local-test", Endpoint: strings.Replace(server.URL, "http", "ws", 1), Generation: generation.NewStore(), Pause: playbackpause.NewStore()}
	for _, option := range options {
		option(&cfg)
	}
	r.gen = cfg.Generation
	rt, err := newStages(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sessionNode, input, response := rt.Session, rt.Input, rt.Response
	// テストからは1つの入口に送り、イベントの種類で文字起こし側か応答生成側へ振り分ける。
	node := &graph.Stage{Upstream: make(chan types.Event)}
	r.node = node
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case e := <-node.Upstream:
				to := input
				switch e.(type) {
				case types.EventResponseRequest, types.EventConversationInput, types.EventAudioSent, types.EventGenerationChanged:
					to = response
				case types.EventRTCPeerOutputSink:
					to = sessionNode
				}
				select {
				case to.Upstream <- e:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	manager := conversationrecorder.NewStage(conversationrecorder.Config{History: r.history})
	managerQueue := eventqueue.New[types.Event](nil)
	r.managerQueue = managerQueue
	go manager.Run(ctx)
	// 外からの入力は、gateway と同じく記録係（conversationrecorder）へイベントとして届ける。
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case input, ok := <-inbound:
				if !ok {
					return
				}
				managerQueue.Push(types.EventConversationInput{ConversationInput: input})
			}
		}
	}()
	go func() {
		for {
			e, ok := managerQueue.Pop(ctx)
			if !ok {
				return
			}
			select {
			case manager.Upstream <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case e, ok := <-manager.Downstream:
				if !ok {
					return
				}
				// 本体と同じく、記録係から届いた記録のうち何を参考情報にするかは Realtime 側で決める。
				if _, ok := e.(types.EventConversationInput); !ok {
					continue
				}
				select {
				case response.Upstream <- e:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	go sessionNode.Run(ctx)
	go input.Run(ctx)
	go response.Run(ctx)
	for _, out := range []*graph.Stage{sessionNode, input, response} {
		go func(out *graph.Stage) {
			for {
				select {
				case <-ctx.Done():
					return
				case e, ok := <-out.Downstream:
					if !ok {
						return
					}
					switch e := e.(type) {
					case types.EventConversationInput:
						managerQueue.Push(e)
					case types.EventVoiceDecision:
						managerQueue.Push(types.EventConversationInput{ConversationInput: e.Record})
					}

					select {
					case r.events <- e:
					case <-ctx.Done():
						return
					}
				}
			}
		}(out)
	}
	if initialText == "__offline__" {
		return r
	}
	node.Upstream <- types.EventRTCPeerOutputSink{RTCPeerOutputSink: types.RTCPeerOutputSink{PeerID: "test", Connected: true}}
	select {
	case r.conn = <-connected:
	case <-ctx.Done():
		t.Fatal("接続できない")
	}
	update := r.wait("session.update")
	session := update["session"].(map[string]any)
	vad := session["audio"].(map[string]any)["input"].(map[string]any)["turn_detection"].(map[string]any)
	if vad["create_response"] != false || vad["interrupt_response"] != false {
		t.Fatal(vad)
	}
	if cfg.TurnDetection == "server_vad" {
		if vad["type"] != "server_vad" || vad["silence_duration_ms"] != float64(800) || vad["eagerness"] != nil {
			t.Fatalf("従来の発話区切り設定が違います: %v", vad)
		}
	} else if vad["type"] != "semantic_vad" || vad["eagerness"] != "auto" || vad["silence_duration_ms"] != nil {
		t.Fatalf("Semantic VADの設定が違います: %v", vad)
	}
	wantNoiseReduction := "far_field"
	if cfg.NoiseReduction != "" {
		wantNoiseReduction = cfg.NoiseReduction
	}
	if nr := session["audio"].(map[string]any)["input"].(map[string]any)["noise_reduction"].(map[string]any); nr["type"] != wantNoiseReduction {
		t.Fatalf("ノイズ除去の設定が違います: %v", nr)
	}
	if _, specified := session["reasoning"]; specified {
		t.Fatal("推論量はAPIのデフォルトに任せます", session)
	}
	if _, ok := session["tools"]; ok {
		t.Fatal("Realtime にツールを渡しています。ツールは頭脳AIだけが持ちます", session["tools"])
	}
	instructions, _ := session["instructions"].(string)
	if strings.Contains(instructions, "Asia/Tokyo") || !strings.Contains(instructions, cfg.Instructions) {
		t.Fatalf("指示に日時が入っているか、元の指示がありません: %s", instructions)
	}
	r.send(map[string]any{"type": "session.updated"})
	r.event(types.EventRealtimeStatus{})
	return r
}
func (r *rig) send(v any) {
	r.t.Helper()
	raw, _ := json.Marshal(v)
	if err := r.conn.Write(r.ctx, websocket.MessageText, raw); err != nil {
		r.t.Fatal(err)
	}
}

// waitResponse は次の応答要求まで待ち、その直前に足した知らせの本文も返す。
func (r *rig) waitResponse() (map[string]any, string) {
	r.event(types.EventSpeechEnd{})
	return nil, ""
}
func (r *rig) wait(kind string) map[string]any {
	r.t.Helper()
	for {
		select {
		case m := <-r.commands:
			if m["type"] == kind {
				return m
			}
		case <-r.ctx.Done():
			r.t.Fatalf("%s が届かない", kind)
			return nil
		}
	}
}

// event は want と同じ型のイベントが届くまで待つ。want にはゼロ値を渡す。
func (r *rig) event(want types.Event) types.Event {
	r.t.Helper()
	for {
		select {
		case e := <-r.events:
			if reflect.TypeOf(e) == reflect.TypeOf(want) {
				return e
			}
		case <-r.ctx.Done():
			r.t.Fatalf("%s が届かない", types.EventName(want))
			return nil
		}
	}
}

// utterance は、Realtimeがユーザーの発話を確定したときのイベントを送る。
func (r *rig) utterance(id string) {
	r.lastItem = id
	r.send(map[string]any{"type": "input_audio_buffer.speech_started", "item_id": id})
	r.send(map[string]any{"type": "input_audio_buffer.speech_stopped", "item_id": id})
	r.send(map[string]any{"type": "input_audio_buffer.committed", "item_id": id})
}

func (r *rig) voiceReply(id, text, reply string, metadata any) {
	r.send(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": r.lastItem, "transcript": text})
}
func (r *rig) waitVoiceInput() types.EventVoiceDecision {
	return r.event(types.EventVoiceDecision{}).(types.EventVoiceDecision)
}

func (r *rig) speak(text string) types.ResponseText {
	r.node.Upstream <- types.EventResponseRequest{ResponseRequest: types.ResponseRequest{GenerationID: r.gen.Next(), Text: text}}
	return r.event(types.EventResponseText{}).(types.EventResponseText).ResponseText
}

func TestAudioInputAndResponseProduceHistoryRecords(t *testing.T) {
	r := newRigWithSpeech(t)
	r.node.Upstream <- types.EventRTCPeerAudioFrame{RTCPeerAudioFrame: types.RTCPeerAudioFrame{PCM: make([]byte, 1920), SampleRate: 48000, Channels: 1}}
	audio := r.wait("input_audio_buffer.append")
	pcm, err := base64.StdEncoding.DecodeString(audio["audio"].(string))
	if err != nil || len(pcm) != 960 {
		t.Fatal(len(pcm), err)
	}
	r.utterance("user1")
	r.waitResponse()
	r.voiceReply("response1", "おはよう", "こんにちは。", nil)
	voice := r.waitVoiceInput()
	if voice.Record.TextRecord().Text != "おはよう" || voice.Reply != "こんにちは。" || !voice.Record.RealtimeContext || !voice.Record.ModelAlreadyKnows {
		t.Fatal(voice)
	}
	spoken := r.speak(voice.Reply)
	r.node.Upstream <- types.EventAudioSent{AudioFrame: types.AudioFrame{GenerationID: spoken.GenerationID, ItemID: spoken.ItemID, SegmentID: "s1", Final: true, Text: spoken.Text}}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		records := r.records()
		if len(records) == 2 {
			if records[0].Role != types.RoleUser || records[0].TextRecord().Text != "おはよう" || !records[0].RealtimeContext || records[1].Role != types.RoleAgent || records[1].TextRecord().Text != "こんにちは。" || !records[1].RealtimeContext {
				t.Fatal(records)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("記録が揃いません", r.records())
}

func TestAPIErrorLeavesPendingStateAndStopsOldPlayback(t *testing.T) {
	r := newRig(t)
	r.utterance("user1")
	r.waitResponse()
	r.send(map[string]any{"type": "error", "error": map[string]any{"code": "invalid_request_error", "message": "生成要求が拒否された"}})
	// 接続状態は realtime-session、世代は realtime-input の出口から出るので、届く順は決まらない。
	var reported, advanced bool
	for !reported || !advanced {
		select {
		case e := <-r.events:
			switch e := e.(type) {
			case types.EventRealtimeStatus:
				reported = reported || e.Status == "error"
			case types.EventGenerationChanged:
				advanced = advanced || e.GenerationID == 1
			}
		case <-r.ctx.Done():
			t.Fatal("エラーの通知か世代の変更が届かない", reported, advanced)
		}
	}
	// disconnectで永久待ちを解消し、次回の接続から文脈を復元できる。
}

// 会話の時計から知らされた最後の会話の時刻を、イベントループで張り直しの判定に使う。
func TestTalkActionUpdatesLastTalk(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	s := newTestStage(t)
	s.queue = eventqueue.New[incoming](nil)
	s.transport = nil
	talk := TalkAction{s: s}
	if talk.After() != 0 {
		t.Fatal("会話のたびにすぐ知らせる必要があります")
	}
	talk.Run(ctx)
	in, ok := s.queue.Pop(ctx)
	if !ok {
		t.Fatal("イベントループへ渡していません")
	}
	at, ok := in.event.(talked)
	if !ok || time.Since(time.Time(at)) > time.Second {
		t.Fatal(in.event)
	}
}

func TestQueuedOldConnectionEventsAreIgnoredImmediatelyAfterDisconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	gen := generation.NewStore()
	gen.Next()
	s := &stage{cfg: Config{Generation: gen, Pause: playbackpause.NewStore()}, controller: generation.NewController(gen), queue: eventqueue.New[incoming](nil), epoch: 1, ready: true, peers: map[string]bool{}, items: map[string]*assistantItem{}, pendingOutput: map[string]bool{}}
	s.session = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event, 10)}
	s.input = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event, 10)}
	s.response = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event, 10)}
	s.queue.Push(incoming{epoch: 1, err: fmt.Errorf("接続切断")})
	s.queue.Push(incoming{epoch: 1, data: []byte(`{"type":"response.output_text.delta","response_id":"old","item_id":"late","delta":"旧接続の後着"}`)})
	s.queue.Push(incoming{epoch: 1, data: []byte(`{"type":"session.updated"}`)})
	done := make(chan struct{})
	go func() { s.run(ctx); close(done) }()
	select {
	case e := <-s.session.Downstream:
		if !types.Is[types.EventRealtimeStatus](e) {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal("切断通知なし")
	}

	// タイマーイベントを後続に入れ、旧データをすべて処理した後に終了する。
	s.queue.Push(incoming{event: time.Now()})
	select {
	case e := <-s.input.Downstream:
		if !types.Is[types.EventGenerationChanged](e) {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal("停止通知なし")
	}
	cancel()
	<-done
	if _, exists := s.items["late"]; exists {
		t.Fatal("旧接続の音声イベントが再投入された")
	}
}
func TestFullySentParagraphsDoNotTriggerInterruptionRepair(t *testing.T) {
	r := newRig(t)
	spoken := r.speak("こんにちは。\n次の文章です。")
	r.wait("conversation.item.create")
	r.node.Upstream <- types.EventAudioSent{AudioFrame: types.AudioFrame{GenerationID: spoken.GenerationID, ItemID: spoken.ItemID, Final: true, Text: "こんにちは。次の文章です。"}}
	r.utterance("user2")
	r.waitResponse()
	r.voiceReply("r2", "合成の発話", "こんにちは。", nil)
	r.waitVoiceInput()
	select {
	case cmd := <-r.commands:
		t.Fatal("全文送信後に不要な中断補正", cmd)
	case <-time.After(20 * time.Millisecond):
	}

}

func TestReconnectKeepsFlaggedCurrentConversationForDecision(t *testing.T) {
	r := newRig(t, func(cfg *Config) { cfg.Instructions = "元のシステム指示" })
	r.utterance("user1")
	r.waitResponse()
	r.voiceReply("r1", "前の会話を覚えて", "", nil)
	if input := r.waitVoiceInput(); input.Record.TextRecord().Text != "前の会話を覚えて" {
		t.Fatal(input)
	}
	r.send(map[string]any{"type": "error", "error": map[string]any{"code": "server_error", "message": "一時的な切断"}})
	select {
	case r.conn = <-r.connections:
	case <-r.ctx.Done():
		t.Fatal("再接続されない")
	}
	update := r.wait("session.update")
	if strings.Contains(update["session"].(map[string]any)["instructions"].(string), "前の会話を覚えて") {
		t.Fatal(update)
	}
	r.send(map[string]any{"type": "session.updated"})
	// Realtime セッション自体には履歴を復元せず、判断AIは同じ会話内のフラグ付き記録を参照する。
	r.utterance("user2")
	r.waitResponse()
	r.voiceReply("r2", "次の確認", "こんにちは。", nil)
	r.waitVoiceInput()
	<-r.decisionInputs // 1回目
	select {
	case input := <-r.decisionInputs:
		if !strings.Contains(input, "U: 前の会話を覚えて") {
			t.Fatal("再接続前の同じ会話の記録が渡っていない", input)
		}
	case <-r.ctx.Done():
		t.Fatal("判断AIが呼ばれない")
	}

}
func TestRotationWaitsForAudioSendCompletion(t *testing.T) {
	r := newRig(t, func(cfg *Config) { cfg.RotateAfter = time.Millisecond })
	spoken := r.speak("まだ音声送信中。")
	select {
	case <-r.connections:
		t.Fatal("音声送信中に接続更新された")
	case <-time.After(1100 * time.Millisecond):
	}
	r.node.Upstream <- types.EventAudioSent{AudioFrame: types.AudioFrame{ItemID: spoken.ItemID, GenerationID: spoken.GenerationID, End: true}}
	select {
	case r.conn = <-r.connections:
	case <-r.ctx.Done():
		t.Fatal("送信終了後に接続更新されない")
	}
	r.wait("session.update")
	r.send(map[string]any{"type": "session.updated"})
}

// 記録の観測時には保存・配送を待つ。配送を担当するgoroutine自体は待機させない。
// waitRecord は、ID の記録が保存されるまで待つ。
func (r *rig) waitRecord(id string) {
	r.t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		for _, record := range r.records() {
			if record.ID == id {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatal("記録が保存されません", id, r.records())
}

// records は、それまでに記録係へ送った記録が保存されるのを待ってから、履歴を返す。
// 記録係は届いた順に保存するので、目印の記録を送り、それが保存されたら先行の記録も保存済みとみなす。目印は返す履歴から除く。
func (r *rig) records() []types.ConversationInput {
	r.marks++
	id := fmt.Sprintf("__mark__/%d", r.marks)
	r.managerQueue.Push(types.EventConversationInput{ConversationInput: types.ConversationInput{ID: id, Role: types.RoleSystem, Record: types.ConversationRecord{}, ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, UserAlreadyKnows: true}}})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		var records []types.ConversationInput
		found := false
		for _, record := range r.history.Snapshot() {
			if record.ID == id {
				found = true
			}
			// 待ち合わせの目印と、セッション開始の目印（別のテストで確かめる）は除く。
			if !strings.HasPrefix(record.ID, "__mark__/") && record.Source != types.SessionStartSource {
				records = append(records, record)
			}
		}
		if found {
			return records
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.t.Fatal("履歴の保存を待てない")
	return nil
}

func isRouteQuestion(p map[string]any) bool {
	return len(p["questions"].([]any)[0].(map[string]any)["choices"].([]any)) == 5
}

func delegateDecision(w http.ResponseWriter, r *http.Request) {
	var p map[string]any
	json.NewDecoder(r.Body).Decode(&p)
	choice := "delegate__check_request"
	if isRouteQuestion(p) {
		choice = "low"
	}
	json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": choice}}})
}
