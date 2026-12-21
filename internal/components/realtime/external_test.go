package realtime

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/types"
)

func testInput(id, text string) types.ConversationInput {
	return types.ConversationInput{ID: id, Role: types.RoleUserPost, Source: types.TextInputSource, Record: types.ConversationRecord{Text: text}, ConversationFlags: types.ConversationFlags{RealtimeContext: true}}
}

func TestContextAdditionDoesNotStartOrInterruptResponse(t *testing.T) {
	s := newTestStage(t)
	s.speaking = true
	before := s.cfg.Generation.Current()
	s.addContext(testInput("one", "実行済み"))
	s.addContext(testInput("one", "再送"))
	item := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
	if !strings.Contains(item["content"].([]any)[0].(map[string]any)["text"].(string), "実行済み") {
		t.Fatal(item)
	}
	noCommand(t, s)
	if !s.speaking || len(s.pendingRequests) > 0 || s.cfg.Generation.Current() != before {
		t.Fatal("情報追加だけで会話状態が変わりました")
	}
	s.transport = nil
	s.addContext(testInput("two", "未接続"))
	if s.connecting {
		t.Fatal("情報追加のために接続しました")
	}
}

func TestExternalRecordsAreUsedOnlyByAcknowledgedResponse(t *testing.T) {
	s := newTestStage(t)
	s.addContext(testInput("before", "ライトをONにした"))
	popCommand(t, s, "conversation.item.create")
	request, _ := startVoice(t, s, "u")
	s.addContext(testInput("after", "新しい結果"))
	popCommand(t, s, "conversation.item.create")
	serverEventForTest(s, map[string]any{"type": "response.created", "response": map[string]any{"id": "response", "metadata": request["metadata"]}})
	if len(s.externalRecords) != 1 || s.externalRecords["after"].ID != "after" {
		t.Fatal(s.externalRecords)
	}
}

// ターンの外の応答依頼（頭脳AIが後から届いた結果に対応した内容）は、先に入れた参考情報の後に、新しい世代で送る。
func TestContextAdditionPrecedesOutOfTurnResponse(t *testing.T) {
	s := newTestStage(t)
	before := s.cfg.Generation.Current()
	s.addContext(testInput("result", "処理結果"))
	s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{Text: "結果を伝えて", NewGeneration: true}})
	item := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
	if !strings.Contains(item["content"].([]any)[0].(map[string]any)["text"].(string), "処理結果") {
		t.Fatal(item)
	}
	reply := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
	if reply["role"] != "assistant" || !strings.Contains(reply["content"].([]any)[0].(map[string]any)["text"].(string), "結果を伝えて") || s.cfg.Generation.Current() == before {
		t.Fatal(reply)
	}
	noCommand(t, s)
}

// 端末がつながっていなくても、応答依頼が届いたら接続し、履歴を復元してから応答する。
func TestDisconnectedAdditionIsRestoredAndRequestRunsWithoutPeer(t *testing.T) {
	inbound := make(chan types.ConversationInput, 1)
	r := createRig(t, "__offline__", inbound)
	inbound <- testInput("stored", "外出した")
	select {
	case <-r.connections:
		t.Fatal("情報追加だけで接続しました")
	case <-time.After(50 * time.Millisecond):
	}
	r.node.Upstream <- types.EventResponseRequest{ResponseRequest: types.ResponseRequest{Text: "今の場所を伝えて", NewGeneration: true}}
	select {
	case r.conn = <-r.connections:
	case <-r.ctx.Done():
		t.Fatal("端末なしの応答依頼で接続しませんでした")
	}
	r.wait("session.update")
	r.send(map[string]any{"type": "session.updated"})
	restored := r.wait("conversation.item.create")["item"].(map[string]any)
	if text := restored["content"].([]any)[0].(map[string]any)["text"].(string); !strings.Contains(text, "外出した") {
		t.Fatal(text)
	}
	if e := r.event(types.EventResponseText{}).(types.EventResponseText); e.Text != "今の場所を伝えて" {
		t.Fatal(e)
	}
}

// 同じ合成音声を、センサー通知の有無だけを変えて流す。履歴保存と Realtime 宛ての通信を分けて確かめる。
func TestSensorIsSavedWithoutLeakingIntoVoiceInput(t *testing.T) {
	for _, withSensor := range []bool{false, true} {
		t.Run(fmt.Sprintf("sensor=%t", withSensor), func(t *testing.T) {
			inbound := make(chan types.ConversationInput, 2)
			r := createRigWithStages(t, "", inbound, newSpeechStages)
			if withSensor {
				inbound <- types.ConversationInput{ID: "sensor", Role: types.RoleSystem, Source: "sensor", Record: types.ConversationRecord{Text: "室温が変化しました"}}
			}
			// 同じ経路の次の投稿を待てば、先の通知が Realtime に送られなかったことも順に確認できる。
			inbound <- testInput("post", "テスト用のメモ")
			item := r.wait("conversation.item.create")["item"].(map[string]any)
			if !strings.Contains(item["content"].([]any)[0].(map[string]any)["text"].(string), "テスト用のメモ") {
				t.Fatal(item)
			}
			if withSensor {
				records := r.records()
				if len(records) != 2 || records[0].ID != "sensor" || records[0].Role != types.RoleSystem {
					t.Fatalf("通知を元の種別のまま保存していません: %v", records)
				}
			}
			r.node.Upstream <- displayFrame("test", 1)
			r.waitAppend(1)
			for _, event := range []string{"speech_started", "speech_stopped", "committed"} {
				r.send(map[string]any{"type": "input_audio_buffer." + event, "item_id": "voice"})
			}
			request, _ := r.waitResponse()
			if request["metadata"].(map[string]any)["voice_item"] != "voice" || request["input"] != nil {
				t.Fatal(request)
			}
		})
	}
}

// 参考情報が届いても、応答用の会話へ送るのは本人のテキスト投稿だけ。未接続時の再送キューにも同じ条件を使う。
func TestPassiveInputAllowlist(t *testing.T) {
	for _, ready := range []bool{true, false} {
		t.Run(fmt.Sprintf("ready=%t", ready), func(t *testing.T) {
			s := newTestStage(t)
			s.ready = ready
			for i, record := range []types.ConversationInput{
				{Role: types.RoleSystem, Source: "sensor", Record: types.ConversationRecord{Text: "室温の変化"}},
				{Role: types.RoleTool, Source: "set_whiteboard", Record: types.ConversationRecord{Text: "ツール結果"}},
				{Role: types.RoleBackground, Source: "web_search", Record: types.ConversationRecord{Text: "背景情報"}},
				{Role: types.RoleUserPost, Source: "http", Record: types.ConversationRecord{Text: "エージェントからの投稿"}},
				{Role: types.RoleUserPost, Source: "unknown", Record: types.ConversationRecord{Text: "新しい種別"}},
				{Role: types.RoleSystem, Source: types.TextInputSource, Record: types.ConversationRecord{Text: "本人の投稿ではない"}},
				{Role: types.RoleUserPost, Source: types.TextInputSource, Record: types.ConversationMediaRecord{MediaID: "attached", MediaType: "image/png"}},
			} {
				record.ID = fmt.Sprint(i)
				s.handle(context.Background(), types.EventConversationInput{ConversationInput: record.WithFlags(types.ConversationFlags{RealtimeContext: true})})
			}
			if len(s.externalOrder) != 0 {
				t.Fatalf("許可していない記録を保持: %v", s.externalOrder)
			}
			for _, flags := range []types.ConversationInput{
				{ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, RealtimeContext: true}},
				{ConversationFlags: types.ConversationFlags{ModelShouldRespond: true, RealtimeContext: true}},
				{},
			} {
				flags = testInput("not-context", "参考情報にしない").WithFlags(flags.ConversationFlags)
				s.handle(t.Context(), types.EventConversationInput{ConversationInput: flags})
			}
			if len(s.externalOrder) != 0 {
				t.Fatalf("参考情報を許可しないフラグの記録を保持: %v", s.externalOrder)
			}
			post := testInput("post", "確認済み")
			post.Metadata = map[string]any{"note": "非公開の付随情報"}
			s.handle(context.Background(), types.EventConversationInput{ConversationInput: post})
			s.ready = true
			s.flushExternal()
			item := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
			content := item["content"].([]any)
			text := content[0].(map[string]any)["text"].(string)
			if item["role"] != "user" || len(content) != 1 || !strings.HasSuffix(text, "\n確認済み") || strings.Contains(text, "非公開の付随情報") {
				t.Fatal(item)
			}
			noCommand(t, s)
		})
	}
}
