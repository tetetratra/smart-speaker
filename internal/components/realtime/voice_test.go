package realtime

import (
	"encoding/json"
	"github.com/tetetratra/smart-speaker/internal/components/decision"
	"github.com/tetetratra/smart-speaker/internal/conversation"
	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/types"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestASRDecisionOnceAndItemIdentity(t *testing.T) {
	s := newTestStage(t)
	s.queue = eventqueue.New[incoming](nil)
	s.cfg.History = newTestHistory(t)
	for _, record := range []types.ConversationInput{
		{ID: "previous-user", Role: types.RoleUser, Source: types.RealtimeSource, Record: types.ConversationRecord{Text: "前の発話"}, ConversationFlags: types.ConversationFlags{RealtimeContext: true}},
		{ID: "previous-agent", Role: types.RoleAgent, Source: types.RealtimeSource, Record: types.ConversationRecord{Text: "前の返答"}, ConversationFlags: types.ConversationFlags{RealtimeContext: true}},
		{ID: "previous-reference", Role: types.RoleBackground, Source: types.BrainSource, Record: types.ConversationRecord{Text: "前の補足"}, ConversationFlags: types.ConversationFlags{RealtimeContext: true}},
		{ID: "hidden", Role: types.RoleUser, Source: types.RealtimeSource, Record: types.ConversationRecord{Text: "フラグなし"}},
	} {
		if err := s.cfg.History.Append(record); err != nil {
			t.Fatal(err)
		}
	}
	calls := make(chan string, 4)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		json.NewDecoder(r.Body).Decode(&payload)
		b, _ := json.Marshal(payload)
		choice := "delegate__check_request"
		if isRouteQuestion(payload) {
			calls <- string(b)
			choice = "low"
		}
		json.NewEncoder(w).Encode(map[string]any{"answers": []map[string]string{{"name": "turn", "type": "choice", "choice": choice}}})
	}))
	defer api.Close()
	s.cfg.Decision = decision.Client{APIKey: "test", Endpoint: api.URL}
	startVoice(t, s, "accepted")
	<-s.input.Downstream
	<-s.input.Downstream
	serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "other", "transcript": "違う発話"})
	noCommand(t, s)
	for i := 0; i < 2; i++ {
		serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "accepted", "transcript": "明日の予定は？"})
	}
	select {
	case input := <-calls:
		if !strings.Contains(input, "明日の予定は？") || !strings.Contains(input, "U: 前の発話\\nA: 前の返答\\n参考（読み上げない）: 前の補足") || strings.Contains(input, "フラグなし") {
			t.Fatal(input)
		}
	case <-time.After(time.Second):
		t.Fatal("判断を呼んでいない")
	}
	in, ok := s.queue.Pop(t.Context())
	if !ok {
		t.Fatal("判断結果なし")
	}
	done := in.event.(decisionDone)
	s.decisionFinished(t.Context(), done)
	s.decisionFinished(t.Context(), done)
	got := (<-s.input.Downstream).(types.EventVoiceDecision)
	if got.Record.TextRecord().Text != "明日の予定は？" || !got.Record.RealtimeContext || !got.Record.ModelAlreadyKnows || got.Reply != "確認してみるね。" || !got.DelegateToBrain || got.Tier != types.BrainTierLow || len(s.input.Downstream) != 0 {
		t.Fatal(got)
	}
	select {
	case <-calls:
		t.Fatal("二重に判断を呼んだ")
	case <-time.After(20 * time.Millisecond):
	}
	noCommand(t, s)
}
func TestLateDecisionDoesNotReachCurrentVoice(t *testing.T) {
	s := newTestStage(t)
	startVoice(t, s, "old")
	previous := s.voice
	<-s.input.Downstream
	<-s.input.Downstream
	startVoice(t, s, "new")
	<-s.input.Downstream
	<-s.input.Downstream
	if previous.ctx.Err() == nil {
		t.Fatal("前の判断がキャンセルされていない")
	}
	s.decisionFinished(t.Context(), decisionDone{turn: previous, transcript: "旧操作", result: decision.Result{Delegate: true, Reply: "確認してみるね。", Pattern: "check_request"}})
	if len(s.recentPhrases) != 0 {
		t.Fatal("古い結果を直近応答に含めた")
	}
	if len(s.input.Downstream) != 0 {
		t.Fatal("古い結果を配送した")
	}
}
func TestEmptyTranscriptionDoesNotDispatch(t *testing.T) {
	s := newTestStage(t)
	startVoice(t, s, "u")
	<-s.input.Downstream
	<-s.input.Downstream
	serverEventForTest(s, map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": "u", "transcript": " "})
	if !s.voice.done || len(s.input.Downstream) != 0 {
		t.Fatal("空の音声が配送された")
	}
}
func TestRecentConversationDoesNotAddQuietNotice(t *testing.T) {
	s := newTestStage(t)
	s.lastTalk = time.Now().Add(-time.Minute)
	startVoice(t, s, "u")
	if !strings.Contains(s.voiceNotes(s.voice), conversation.TimeNotice(s.voice.latest().requestedAt)) {
		t.Fatal("現在日時の通知がありません")
	}
	if strings.Contains(s.voiceNotes(s.voice), "空いています") {
		t.Fatal("時間の空きが誤って追加")
	}
}
func TestOutOfTurnSpeechWaitsUntilVoiceDeliverySettles(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		delegate    bool
		responds    bool
	}{
		{"先に直接返答", "こんにちは。", false, true},
		{"一次応答なしで頭脳AIに任せる", "", true, true},
		{"頭脳AIが無応答を選ぶ", "", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestStage(t)
			ctx := t.Context()
			gen := s.cfg.Generation.Current()
			startVoice(t, s, "u")
			<-s.input.Downstream
			<-s.input.Downstream

			s.handle(ctx, types.EventResponseRequest{ResponseRequest: types.ResponseRequest{NewGeneration: true, Text: "後から来た通知。"}})
			noCommand(t, s)
			s.decisionFinished(ctx, decisionDone{turn: s.voice, transcript: "明日のこと", result: decision.Result{Reply: tc.reply, Delegate: tc.delegate}})
			input := (<-s.input.Downstream).(types.EventVoiceDecision)
			if s.cfg.Generation.Current() != gen || input.GenerationID != gen {
				t.Fatal("返答を配送している間に外部通知が世代を進めた")
			}
			noCommand(t, s)
			toRead := "元の発話への返答。"
			change := types.EventGenerationChanged{GenerationChanged: types.GenerationChanged{GenerationID: s.cfg.Generation.Next()}}
			s.handle(ctx, change)
			s.handle(ctx, types.EventVoiceTurnSettled{RecordID: "古い発話"})
			noCommand(t, s)
			if tc.responds {
				s.handle(ctx, types.EventResponseRequest{ResponseRequest: types.ResponseRequest{GenerationID: change.GenerationID, Text: toRead}})
				item := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
				if got := item["content"].([]any)[0].(map[string]any)["text"]; got != toRead {
					t.Fatal(item)
				}
				s.handle(ctx, types.EventAudioSent{AudioFrame: types.AudioFrame{GenerationID: change.GenerationID, ItemID: item["id"].(string), SegmentID: "s", Final: true, End: true, Text: toRead}})
			}
			noCommand(t, s)
			s.handle(ctx, types.EventVoiceTurnSettled{RecordID: input.Record.ID})
			item := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
			if got := item["content"].([]any)[0].(map[string]any)["text"]; got != "後から来た通知。" {
				t.Fatal(item)
			}
		})
	}
}

func TestRecentPhrasesKeepsOnlyLastThreeAccepted(t *testing.T) {
	s := newTestStage(t)
	for _, id := range []string{"one", "two", "three", "four", "ignored"} {
		startVoice(t, s, id)
		<-s.input.Downstream
		<-s.input.Downstream
		result := decision.Result{Pattern: id, Reply: id}
		if id == "ignored" {
			result = decision.Result{}
		}
		done := decisionDone{turn: s.voice, result: result, transcript: "fixture"}
		s.decisionFinished(t.Context(), done)
		<-s.input.Downstream
		s.decisionFinished(t.Context(), done) // 重複した完了通知も数えない。
	}
	if got := s.recentPhrases; len(got) != 3 || got[0].Pattern != "two" || got[1].Pattern != "three" || got[2].Pattern != "four" {
		t.Fatal(got)
	}
}
