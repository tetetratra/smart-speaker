package realtime

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// 候補は、日時の知らせを会話に足してから、会話の外の応答で作らせる。この候補だけへの指示は instructions で渡す。
func TestCandidatesAreMadeOutOfBand(t *testing.T) {
	s := newTestStage(t)
	s.cfg.Instructions = "システムプロンプト"
	s.handle(context.Background(), types.EventResponseCandidates{ResponseCandidatesRequest: types.ResponseCandidatesRequest{UtteranceID: "1/u1", GenerationID: 1,
		Candidates: []types.ResponseCandidate{{Kind: types.CandidateRespond}, {Kind: types.CandidateFirst, Notice: "答えを用意中。"}}}})
	respond := popCommand(t, s, "response.create")["response"].(map[string]any)
	first := popCommand(t, s, "response.create")["response"].(map[string]any)
	if respond["conversation"] != "none" || respond["instructions"] != nil || respond["metadata"].(map[string]string)[candidateKindKey] != "respond" {
		t.Fatal(respond)
	}
	if first["conversation"] != "none" || first["instructions"] != "システムプロンプト\n\n## この応答だけへの指示\n答えを用意中。" || first["metadata"].(map[string]string)[candidateUtteranceKey] != "1/u1" {
		t.Fatal(first)
	}
	// 候補は生成中の応答として扱わない。
	metadata := map[string]any{candidateKindKey: "first", candidateUtteranceKey: "1/u1"}
	serverEventForTest(s, map[string]any{"type": "response.created", "response": map[string]any{"id": "c1", "metadata": metadata}})
	if s.active != "" {
		t.Fatal(s.active)
	}
	// 前置きと最終回答に同じ文が出たら、最終回答だけを使う。
	serverEventForTest(s, map[string]any{"type": "response.done", "response": map[string]any{"id": "c1", "status": "completed", "metadata": metadata, "output": []any{
		map[string]any{"type": "message", "phase": "commentary", "content": []any{map[string]any{"text": "予定をのぞいてみるね。"}}},
		map[string]any{"type": "message", "phase": "final_answer", "content": []any{map[string]any{"text": "予定をのぞいてみるね。"}}},
	}}})
	got := (<-s.response.Downstream).(types.EventResponseCandidate)
	if got.UtteranceID != "1/u1" || got.Kind != types.CandidateFirst || got.Text != "予定をのぞいてみるね。" || !got.OK {
		t.Fatal(got)
	}
	// 作れなかった候補と、接続を閉じて届かなくなった候補は、OK が false で返す。
	serverEventForTest(s, map[string]any{"type": "response.done", "response": map[string]any{"id": "c2", "status": "cancelled",
		"metadata": map[string]any{candidateKindKey: "respond", candidateUtteranceKey: "1/u1"}}})
	if got := (<-s.response.Downstream).(types.EventResponseCandidate); got.OK || got.Kind != types.CandidateRespond {
		t.Fatal(got)
	}
	if len(s.candidatesInFlight) != 0 {
		t.Fatal(s.candidatesInFlight)
	}
}

// 接続を閉じたら、できあがっていない候補を作れなかったものとして返す。接続していなければ、すぐに返す。
func TestCandidatesFailWithoutConnection(t *testing.T) {
	s := newTestStage(t)
	s.handle(context.Background(), types.EventResponseCandidates{ResponseCandidatesRequest: types.ResponseCandidatesRequest{UtteranceID: "1/u1",
		Candidates: []types.ResponseCandidate{{Kind: types.CandidateRespond}}}})
	s.failCandidates(context.Background())
	if got := (<-s.response.Downstream).(types.EventResponseCandidate); got.OK || got.UtteranceID != "1/u1" {
		t.Fatal(got)
	}
	s.ready = false
	s.handle(context.Background(), types.EventResponseCandidates{ResponseCandidatesRequest: types.ResponseCandidatesRequest{UtteranceID: "1/u2",
		Candidates: []types.ResponseCandidate{{Kind: types.CandidateFirst}}}})
	if got := (<-s.response.Downstream).(types.EventResponseCandidate); got.OK || got.UtteranceID != "1/u2" {
		t.Fatal(got)
	}
}

// 文章を渡された応答依頼は、応答を作らせずに assistant の item として会話に足し、その ID で読み上げへ流す。
// 読み上げ済みの記録は、ふつうの応答と同じくこの ID で残る。続く応答依頼もそのまま送る。
func TestRequestWithTextSpeaksIt(t *testing.T) {
	s := newTestStage(t)
	gen := s.cfg.Generation.Current()
	s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{GenerationID: gen, Text: "予定をのぞいてみるね"}})
	s.handle(context.Background(), types.EventResponseRequest{ResponseRequest: types.ResponseRequest{GenerationID: gen, Text: "会議が1件あるよ。"}})
	create := popCommand(t, s, "conversation.item.create")
	item := create["item"].(map[string]any)
	id := item["id"].(string)
	if item["role"] != "assistant" || item["content"].([]any)[0].(map[string]any)["text"] != "予定をのぞいてみるね" || !strings.HasPrefix(id, "item_") {
		t.Fatal(create)
	}
	text := (<-s.response.Downstream).(types.EventResponseText)
	done := (<-s.response.Downstream).(types.EventResponseText)
	if text.ItemID != id || text.Text != "予定をのぞいてみるね" || text.GenerationID != gen || !done.Done || done.ItemID != id {
		t.Fatal(text, done)
	}
	// 続く頭脳AIの答えも、生成を挟まず同じ入口で読み上げる。
	answer := popCommand(t, s, "conversation.item.create")["item"].(map[string]any)
	if answer["role"] != "assistant" || answer["content"].([]any)[0].(map[string]any)["text"] != "会議が1件あるよ。" {
		t.Fatal(answer)
	}
	answerText := (<-s.response.Downstream).(types.EventResponseText)
	answerDone := (<-s.response.Downstream).(types.EventResponseText)
	if answerText.Text != "会議が1件あるよ。" || answerText.GenerationID != gen || !answerDone.Done {
		t.Fatal(answerText, answerDone)
	}
	noCommand(t, s)
	s.sent(context.Background(), types.AudioFrame{GenerationID: gen, ItemID: id, SegmentID: id + "/0", Final: true, Text: "予定をのぞいてみるね"})
	record := (<-s.response.Downstream).(types.EventConversationInput).Record
	if record.Role != types.RoleAgent || record.Text != "予定をのぞいてみるね" || record.ID != fmt.Sprintf("%d/%s/0", s.epoch, id) {
		t.Fatal(record)
	}
}

func TestExecutionHandoffRequiresCompletedRespondCandidate(t *testing.T) {
	for _, tc := range []struct {
		kind         types.CandidateKind
		status, name string
		want         bool
	}{
		{types.CandidateRespond, "completed", executionHandoff, true},
		{types.CandidateRespond, "failed", executionHandoff, false},
		{types.CandidateRespond, "completed", "other", false},
		{types.CandidateFirst, "completed", executionHandoff, false},
	} {
		s := newTestStage(t)
		ut := "new"
		s.candidatesInFlight[ut+"\x00"+string(tc.kind)] = types.ResponseCandidateResult{}
		serverEventForTest(s, map[string]any{"type": "response.done", "response": map[string]any{"id": "id", "status": tc.status,
			"metadata": map[string]string{candidateKindKey: string(tc.kind), candidateUtteranceKey: ut},
			"output":   []map[string]any{{"type": "function_call", "name": tc.name, "arguments": "{}"}}}})
		var matches []types.EventResponseCandidate
		for len(s.response.Downstream) > 0 {
			if got, ok := (<-s.response.Downstream).(types.EventResponseCandidate); ok {
				matches = append(matches, got)
			}
		}
		if len(matches) != 1 || matches[0].Handoff != tc.want {
			t.Fatal(matches, tc)
		}
	}
}
