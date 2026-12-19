package realtime

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func request(s *stage, notice string) {
	s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{GenerationID: s.cfg.Generation.Current(), Notice: notice}})
}

func finishResponse(s *stage, id string, metadata any) {
	serverEventForTest(s, map[string]any{"type": "response.created", "response": map[string]any{"id": id, "metadata": metadata}})
	serverEventForTest(s, map[string]any{"type": "response.done", "response": map[string]any{"id": id, "status": "completed"}})
}

// 生成中に届いた応答依頼は、届いた順にためておき、前の応答が終わってから1件ずつ送る（一次応答のあとに本回答）。
func TestResponseRequestsAreSentOneByOneInOrder(t *testing.T) {
	s := newTestStage(t)
	request(s, "一次応答の指示")
	first, notice := popResponse(t, s)
	if !strings.Contains(notice, "一次応答の指示") {
		t.Fatal(notice)
	}
	request(s, "本回答の指示")
	request(s, "次の指示")
	// 一次応答の生成が終わるまでは送らない。
	noCommand(t, s)
	finishResponse(s, "first", first["metadata"])
	second, notice := popResponse(t, s)
	if !strings.Contains(notice, "本回答の指示") {
		t.Fatal("届いた順に送っていません", notice)
	}
	noCommand(t, s)
	finishResponse(s, "second", second["metadata"])
	if _, notice = popResponse(t, s); !strings.Contains(notice, "次の指示") {
		t.Fatal(notice)
	}
}

// ユーザーが話し足して世代が進んだら、前のターンの応答依頼は送らない。
func TestStaleResponseRequestIsDropped(t *testing.T) {
	s := newTestStage(t)
	s.active = "existing"
	request(s, "古いターンの指示")
	s.controller.Start("user2")
	s.active = ""
	s.maybeRespond(context.Background())
	noCommand(t, s)
	if len(s.pendingRequests) != 0 {
		t.Fatal(s.pendingRequests)
	}
}

// ターンの外の応答依頼は、ユーザーが話しても捨てず、読み上げ中の応答が終わってから新しい世代で送る。
func TestOutOfTurnRequestWaitsForPlaybackAndStartsNewGeneration(t *testing.T) {
	s := newTestStage(t)
	current := s.cfg.Generation.Current()
	s.items["playing"] = &assistantItem{generation: current}
	s.pendingOutput["playing"] = true
	s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{Notice: "後から届いた結果", NewGeneration: true}})
	noCommand(t, s)
	if s.cfg.Generation.Current() != current {
		t.Fatal("読み上げ中に新しい世代を始めて、読み上げを止めました")
	}
	// 読み上げが終わったら送る。
	s.sent(context.Background(), types.AudioFrame{ItemID: "playing", GenerationID: current, End: true})
	s.maybeRespond(context.Background())
	response, notice := popResponse(t, s)
	if !strings.Contains(notice, "後から届いた結果") || s.cfg.Generation.Current() == current {
		t.Fatal(notice)
	}
	if response["metadata"].(map[string]string)["generation"] == "" {
		t.Fatal(response)
	}
}

// 同じ応答に最終回答があれば、前置き（phase が commentary）の item は読み上げない。
// 前置きと最終回答が同じ文になり、二重に読み上げてしまうため。
func TestCommentaryItemIsNotSpoken(t *testing.T) {
	s := newTestStage(t)
	request(s, "")
	first, _ := popResponse(t, s)
	serverEventForTest(s, map[string]any{"type": "response.created", "response": map[string]any{"id": "r1", "metadata": first["metadata"]}})
	for _, item := range []map[string]any{{"id": "pre", "phase": "commentary"}, {"id": "final", "phase": "final_answer"}} {
		serverEventForTest(s, map[string]any{"type": "response.output_item.added", "response_id": "r1", "item": map[string]any{"id": item["id"], "type": "message", "phase": item["phase"]}})
		serverEventForTest(s, map[string]any{"type": "response.output_text.delta", "response_id": "r1", "item_id": item["id"], "delta": "ちょっと見てみるね。"})
		serverEventForTest(s, map[string]any{"type": "response.output_text.done", "response_id": "r1", "item_id": item["id"], "text": "ちょっと見てみるね。"})
	}
	var spoken []string
	for len(s.response.Downstream) > 0 {
		if e, ok := (<-s.response.Downstream).(types.EventResponseText); ok && e.Text != "" {
			spoken = append(spoken, e.ItemID+":"+e.Text)
		}
	}
	if strings.Join(spoken, ",") != "final:ちょっと見てみるね。" {
		t.Fatal(spoken)
	}
}

// 一次応答のように前置きの item だけが返った応答は、応答の終わりで前置きを読み上げる。
func TestCommentaryOnlyResponseIsSpokenAtDone(t *testing.T) {
	s := newTestStage(t)
	request(s, "一次応答の指示")
	first, _ := popResponse(t, s)
	serverEventForTest(s, map[string]any{"type": "response.created", "response": map[string]any{"id": "r1", "metadata": first["metadata"]}})
	serverEventForTest(s, map[string]any{"type": "response.output_item.added", "response_id": "r1", "item": map[string]any{"id": "pre", "type": "message", "phase": "commentary"}})
	serverEventForTest(s, map[string]any{"type": "response.output_text.delta", "response_id": "r1", "item_id": "pre", "delta": "ちょっと見てみるね。"})
	serverEventForTest(s, map[string]any{"type": "response.output_text.done", "response_id": "r1", "item_id": "pre", "text": "ちょっと見てみるね。"})
	for len(s.response.Downstream) > 0 {
		if e, ok := (<-s.response.Downstream).(types.EventResponseText); ok {
			t.Fatal("応答の終わりより前に前置きを流しました", e)
		}
	}
	serverEventForTest(s, map[string]any{"type": "response.done", "response": map[string]any{"id": "r1", "status": "completed"}})
	var spoken []string
	done := false
	for len(s.response.Downstream) > 0 {
		if e, ok := (<-s.response.Downstream).(types.EventResponseText); ok {
			if e.Text != "" {
				spoken = append(spoken, e.ItemID+":"+e.Text)
			}
			done = done || e.Done
		}
	}
	if strings.Join(spoken, ",") != "pre:ちょっと見てみるね。" || !done {
		t.Fatal(spoken, done)
	}
}

// セッションは、30分以上たって5分会話がないとき、または55分たったときに張り直す。
func TestShouldRotate(t *testing.T) {
	now := time.Now()
	s := &stage{cfg: Config{RotateAfter: 55 * time.Minute, Pause: playbackpause.NewStore()}}
	for _, c := range []struct {
		age, quiet time.Duration
		want       bool
	}{
		{20 * time.Minute, 10 * time.Minute, false},
		{35 * time.Minute, 2 * time.Minute, false},
		{35 * time.Minute, 6 * time.Minute, true},
		{56 * time.Minute, 0, true},
	} {
		s.started, s.lastTalk = now.Add(-c.age), now.Add(-c.quiet)
		if got := s.shouldRotate(now); got != c.want {
			t.Fatal(c, got)
		}
	}
}

// セッションを張ったら、振り分けが今のセッションの範囲を読めるよう、目印の記録を画面に出さずに残す。
func TestSessionStartIsRecorded(t *testing.T) {
	r := newRig(t)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		for _, record := range r.history.Snapshot() {
			if record.Source == types.SessionStartSource {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("セッション開始の目印がありません", r.history.Snapshot())
}

// 発話が確定したら、今回の音声を指定して、会話の外の応答で書き起こさせ、結果をユーザーの発話の記録にする。
// 書き起こしの応答は生成中の応答として扱わないので、応答依頼はそのまま送れる。
func TestCommittedAudioIsTranscribedOutOfBand(t *testing.T) {
	s := newTestStage(t)
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_started", "item_id": "user1"})
	gen := s.cfg.Generation.Current()
	<-s.transcription.Downstream
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.committed", "item_id": "user1"})
	request := popCommand(t, s, "response.create")["response"].(map[string]any)
	if request["conversation"] != "none" || !reflect.DeepEqual(request["input"], []any{map[string]any{"type": "item_reference", "id": "user1"}}) {
		t.Fatal(request)
	}
	// 発話の確定を、記録と同じ ID で会話の流れへ知らせる（候補を作らせるかは会話の流れが決める）。
	committed := (<-s.transcription.Downstream).(types.EventUtteranceCommitted)
	if committed.UtteranceID != s.recordID("user1") || committed.GenerationID != gen {
		t.Fatal(committed)
	}
	metadata := map[string]any{transcriptMetadataKey: "user1"}
	serverEventForTest(s, map[string]any{"type": "response.created", "response": map[string]any{"id": "t1", "metadata": metadata}})
	if s.active != "" {
		t.Fatal("書き起こしの応答を生成中の応答として扱いました", s.active)
	}
	serverEventForTest(s, map[string]any{"type": "response.done", "response": map[string]any{"id": "t1", "status": "completed", "metadata": metadata,
		"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": " 明日の天気を教えて\n"}}}}}})
	record := (<-s.transcription.Downstream).(types.EventConversationInput).Record
	if record.Role != types.RoleUser || record.Text != "明日の天気を教えて" || record.GenerationID != gen {
		t.Fatal(record)
	}
}

// 話し始めでは、相槌かもしれないので世代を進めず、読み上げを止めるだけにする。
func TestSpeechStartPausesWithoutAdvancingGeneration(t *testing.T) {
	s := newTestStage(t)
	before := s.cfg.Generation.Current()
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_started", "item_id": "user1"})
	if e := <-s.transcription.Downstream; !types.Is[types.EventSpeechStart](e) {
		t.Fatal(e)
	}
	if s.cfg.Generation.Current() != before || s.userGenerations["user1"] != before {
		t.Fatal("話し始めで世代を進めました", s.cfg.Generation.Current())
	}
	if !paused(s.cfg.Pause) {
		t.Fatal("話し始めで読み上げを止めていません")
	}
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_stopped", "item_id": "user1"})
	if e := <-s.transcription.Downstream; !types.Is[types.EventSpeechEnd](e) {
		t.Fatal(e)
	}
	if !paused(s.cfg.Pause) {
		t.Fatal("判定を待たずに読み上げを再開しました")
	}
}

// 会話の流れが割り込みと判定して世代を進めたら、読み上げきれなかった応答が遮られたことを記録する。
func TestInterruptionIsRecordedWhenFlowAdvancesGeneration(t *testing.T) {
	s := newTestStage(t)
	gen := s.cfg.Generation.Current()
	s.items["a1"] = &assistantItem{generation: gen, generated: "明日は晴れで、夕方から雨です。", sent: "明日は晴れで、"}
	s.itemOrder = []string{"a1"}
	s.pendingOutput["a1"] = true
	s.handle(context.Background(), types.EventGenerationChanged{GenerationChanged: types.GenerationChanged{GenerationID: s.cfg.Generation.Next()}})
	record := (<-s.response.Downstream).(types.EventConversationInput).Record
	if record.Text != interruptedText || record.GenerationID != gen {
		t.Fatal(record)
	}
}

// paused は、一時停止の hook を付けたステージで、音声フレームを受け取れずに待たされるかを確かめる。
func paused(pause *playbackpause.Store) bool {
	st := &graph.Stage{Upstream: make(chan types.Event, 1)}
	playbackpause.AttachHold(st, pause)
	st.Upstream <- types.EventAudioFrame{}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, ok := st.Receive(ctx)
	return !ok
}

// 読み上げきれていない応答があるときに話し始めたら、その発話の記録に、話している途中で止めた印を付ける。
func TestSpeechStartDuringOutputMarksRecord(t *testing.T) {
	for _, speaking := range []bool{true, false} {
		s := newTestStage(t)
		if speaking {
			s.items["a1"] = &assistantItem{generation: s.cfg.Generation.Current(), generated: "来週の予定は3件あります。1件目は"}
			s.pendingOutput["a1"] = true
		}
		serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_started", "item_id": "user1"})
		<-s.transcription.Downstream
		metadata := map[string]any{transcriptMetadataKey: "user1"}
		serverEventForTest(s, map[string]any{"type": "response.done", "response": map[string]any{"id": "t1", "status": "completed", "metadata": metadata,
			"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": "うん"}}}}}})
		record := (<-s.transcription.Downstream).(types.EventConversationInput).Record
		if paused, _ := record.Metadata[types.SpeechPausedMetadataKey].(bool); paused != speaking {
			t.Fatal(speaking, record)
		}
	}
}

// 書き起こしには、会話の全履歴ではなく、実際に送信した最後の一区切りと今回の音声だけを使う。
func TestTranscriptionUsesOnlySpokenSegmentAndCommittedAudio(t *testing.T) {
	s := newTestStage(t)
	ctx := context.Background()
	s.handle(ctx, types.EventConversationInput{ConversationInput: testInput("post", "読まないテキスト投稿")})
	popCommand(t, s, "conversation.item.create")
	s.handle(ctx, types.EventResponseRequest{ResponseRequest: types.ResponseRequest{GenerationID: s.cfg.Generation.Current(), Text: "最初。次。まだ読んでいない。", Reference: "補足"}})
	popCommand(t, s, "conversation.item.create") // 読み上げない補足
	id := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)["id"].(string)
	for i, part := range []string{"最初。", "次。", "まだ読んでいない。"} {
		s.sent(ctx, types.AudioFrame{ItemID: id, GenerationID: s.cfg.Generation.Current(), SegmentID: fmt.Sprint(i), Text: part, Final: i < 2})
	}
	s.sendNotice(time.Now(), "応答専用の指示")
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.speech_started", "item_id": "now"})
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.committed", "item_id": "now"})
	got := popCommand(t, s, "response.create")["response"].(map[string]any)
	want := []any{map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": "次。"}}}, map[string]any{"type": "item_reference", "id": "now"}}
	if got["conversation"] != "none" || !reflect.DeepEqual(got["input"], want) {
		t.Fatalf("書き起こしの入力: %#v", got["input"])
	}
}

// 以前の応答を、新しい会話の文脈として持ち込まない。
func TestTranscriptionDoesNotUseEarlierConversation(t *testing.T) {
	for _, name := range []string{"間が空いた", "入力端末の切り替え"} {
		t.Run(name, func(t *testing.T) {
			s := newTestStage(t)
			s.lastSpoken = types.ConversationRecord{Text: "前の話", CreatedAt: time.Now()}
			if name == "間が空いた" {
				s.lastSpoken.CreatedAt = s.lastSpoken.CreatedAt.Add(-quietFor)
			} else {
				s.discardInput()
				popCommand(t, s, "input_audio_buffer.clear")
			}
			s.userGenerations["current"] = s.cfg.Generation.Current()
			s.transcribe("current")
			request := popCommand(t, s, "response.create")["response"].(map[string]any)
			if !reflect.DeepEqual(request["input"], []any{map[string]any{"type": "item_reference", "id": "current"}}) {
				t.Fatal(request)
			}
		})
	}
}
