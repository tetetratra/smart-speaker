package realtime

import (
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestCommittedVoiceUsesOneResponseAndDeliversTheThreeValues(t *testing.T) {
	s := newTestStage(t)
	current := s.cfg.Generation.Current()
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.committed", "item_id": "unknown"})
	noCommand(t, s)
	request, note := startVoice(t, s, "admitted")
	if request["conversation"] != "none" || request["metadata"].(map[string]string)["voice_item"] != "admitted" ||
		request["tool_choice"].(map[string]string)["name"] != voiceResultFunction || !strings.Contains(note, "時間が空いています") {
		t.Fatal(request, note)
	}
	serverEventForTest(s, map[string]any{"type": "input_audio_buffer.committed", "item_id": "admitted"})
	noCommand(t, s)
	<-s.input.Downstream
	<-s.input.Downstream

	meta := request["metadata"]
	output := voiceFunctionBody(" 昨日の予定は？ ", " 見てみるね。 ", true)
	done := voiceWireEvent("response.done", "r", "completed", meta, output)
	serverEventForTest(s, done)
	if len(s.input.Downstream) != 0 {
		t.Fatal("response.createdを受け取っていない結果を受理した")
	}
	serverEventForTest(s, voiceWireEvent("response.created", "r", "in_progress", meta))
	serverEventForTest(s, voiceWireEvent("response.done", "mismatch", "completed", meta, output))
	serverEventForTest(s, voiceWireEvent("response.done", "r", "completed", map[string]string{
		"voice_request": meta.(map[string]string)["voice_request"], "voice_item": "違う発話"}, output))
	if len(s.input.Downstream) != 0 {
		t.Fatal("別の応答・発話を受理した")
	}
	serverEventForTest(s, done)
	serverEventForTest(s, done)
	if len(s.input.Downstream) != 1 {
		t.Fatal("同じ発話の結果が一度だけ届く必要がある")
	}
	got := (<-s.input.Downstream).(types.EventConversationInput)
	if got.Record.ID != "1/admitted" || got.Record.Text != "昨日の予定は？" || got.Record.GenerationID != current ||
		got.VoiceReply == nil || got.VoiceReply.Text != "見てみるね。" || !got.VoiceReply.DelegateToBrain || got.Record.ShowsOnWhiteboard() || !got.Record.SharesWithRealtime() || !got.Record.RequestsBrain() {
		t.Fatal(got)
	}
	noCommand(t, s) // 関数の結果を返したり、二度目のモデル呼び出しをしたりしない。
}

func TestVoiceIgnoresLateResponseAfterNewSpeechOrDeviceChange(t *testing.T) {
	for _, tc := range []string{"新しい発話", "選択端末が変更"} {
		t.Run(tc, func(t *testing.T) {
			s := newTestStage(t)
			s.cfg.Display = display.NewStore()
			s.cfg.Display.Join("first", "端末1")
			first, _ := startVoice(t, s, "old")
			meta := first["metadata"]
			serverEventForTest(s, voiceWireEvent("response.created", "first", "in_progress", meta))
			<-s.input.Downstream
			<-s.input.Downstream
			if tc == "新しい発話" {
				previous := s.voice.ctx
				startVoice(t, s, "now")
				if previous.Err() == nil {
					t.Fatal("前の返答の配送を取り消していない")
				}
				<-s.input.Downstream
				<-s.input.Downstream
			} else {
				s.cfg.Display.Join("second", "端末2")
				if err := s.cfg.Display.Select("端末1"); err != nil {
					t.Fatal(err)
				}
			}
			serverEventForTest(s, voiceWireEvent("response.done", "first", "completed", meta, voiceFunctionBody("古い依頼", "古い返答", true)))
			if len(s.input.Downstream) != 0 {
				t.Fatal("古い応答が会話の進行に届いた")
			}
		})
	}
}

func TestVoiceNeverSpeaksForEmptyInvalidOrIncompleteInput(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		payload      []map[string]any
		recordError  bool
	}{
		{"雑音だけ", "completed", []map[string]any{voiceFunctionBody("", "", false)}, false},
		{"発話は空で委譲だけ", "completed", []map[string]any{voiceFunctionBody("", "", true)}, true},
		{"応答が取り消された", "cancelled", []map[string]any{voiceFunctionBody("操作して", "", true)}, false},
		{"部分的な応答", "incomplete", []map[string]any{voiceFunctionBody("操作して", "", true)}, true},
		{"二重の関数出力", "completed", []map[string]any{voiceFunctionBody("操作して", "", true), voiceFunctionBody("操作して", "", true)}, true},
		{"関数出力がない", "completed", []map[string]any{{"type": "message"}}, true},
		{"拒否を返した", "completed", []map[string]any{{"type": "message", "content": []map[string]string{{"type": "refusal"}}}, voiceFunctionBody("操作して", "", true)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestStage(t)
			request, _ := startVoice(t, s, "u")
			<-s.input.Downstream
			<-s.input.Downstream
			meta := request["metadata"]
			serverEventForTest(s, voiceWireEvent("response.created", "r", "in_progress", meta))
			serverEventForTest(s, voiceWireEvent("response.done", "r", tc.status, meta, tc.payload...))
			if len(s.input.Downstream) != 0 || paused(s.cfg.Pause) {
				t.Fatal("会話の進行に渡すか、一時停止が解除されなかった")
			}
			if tc.recordError {
				record := (<-s.response.Downstream).(types.EventConversationInput).Record
				if record.Error == "" || record.Role != types.RoleSystem {
					t.Fatal(record)
				}
			}
			if len(s.response.Downstream) != 0 {
				t.Fatal("エラーの記録以外が出た")
			}
			noCommand(t, s)
		})
	}
}

func TestThreeVoiceFieldsRequireExactKeysAndTypes(t *testing.T) {
	for _, bad := range []string{
		`{"transcript":"確定","reply":"","delegate_to_brain":false,"delegate_to_brain":true}`,
		`{"transcript":"確定","reply":"","delegate_to_brain":null}`,
		`{"transcript":"確定","reply":"","delegate_to_brain":"true"}`,
		`{"transcript":"確定","reply":123,"delegate_to_brain":true}`,
		`{"transcript":"確定","reply":{},"delegate_to_brain":true}`,
		`{"transcript":"確定","reply":""}`,
		`{"transcript":"確定","reply":"","delegate_to_brain":false,"extra":"値"}`,
		`{"transcript":"確定","reply":"","delegate_to_brain":false} {}`,
	} {
		if _, err := parseVoiceFields(bad); err == nil {
			t.Errorf("不正な引数を受け付けた: %s", bad)
		}
	}
	if got, err := parseVoiceFields(`{"transcript":"うん","reply":"","delegate_to_brain":false}`); err != nil || got.transcript != "うん" || got.reply != "" || got.delegate {
		t.Fatal(got, err)
	}
}

func TestRecentConversationDoesNotAddQuietNotice(t *testing.T) {
	s := newTestStage(t)
	s.lastTalk = time.Now().Add(-time.Minute)
	s.cfg.QuietAfter = 5 * time.Minute
	_, notice := startVoice(t, s, "u")
	if strings.Contains(notice, "空いています") {
		t.Fatal(notice)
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
			request, _ := startVoice(t, s, "u")
			<-s.input.Downstream
			<-s.input.Downstream
			meta := request["metadata"]
			s.handle(ctx, types.EventResponseRequest{ResponseRequest: types.ResponseRequest{NewGeneration: true, Text: "後から来た通知。"}})
			noCommand(t, s)
			serverEventForTest(s, voiceWireEvent("response.created", "r", "in_progress", meta))
			serverEventForTest(s, voiceWireEvent("response.done", "r", "completed", meta, voiceFunctionBody("明日のこと", tc.reply, tc.delegate)))
			input := (<-s.input.Downstream).(types.EventConversationInput)
			if s.cfg.Generation.Current() != gen || input.Record.GenerationID != gen {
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
