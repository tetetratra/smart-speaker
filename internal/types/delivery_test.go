package types

import (
	"encoding/json"
	"testing"
)

func TestExternalInputDecidesRespondAndKeepsMetadata(t *testing.T) {
	quiet := ExternalInput(ConversationInput{ID: "a", Role: RoleSystem, Record: ConversationRecord{Text: "記録だけ"}}, json.RawMessage(`{"delivery":"history_only","schedule_id":"s1"}`))
	if quiet.ModelShouldRespond || quiet.ModelAlreadyKnows || quiet.UserAlreadyKnows || !quiet.External || quiet.Role != RoleSystem {
		t.Fatal(quiet)
	}
	// delivery は制御情報なので残さず、識別情報だけを付随情報に残す。
	if quiet.Metadata["context"] != `{"schedule_id":"s1"}` {
		t.Fatal(quiet.Metadata)
	}
	respond := ExternalInput(ConversationInput{ID: "b", Role: RoleBackground, Record: ConversationRecord{}}, nil)
	if !respond.ModelShouldRespond || respond.Role != RoleBackground || respond.Metadata != nil {
		t.Fatal(respond)
	}
}

func TestOutputError(t *testing.T) {
	for output, want := range map[string]string{
		`{"error":"失敗"}`:       "失敗",
		`{"error":{"code":1}}`: `{"code":1}`,
		`{"error":null}`:       "",
		`{"ok":true}`:          "",
		`JSONではない`:             "",
	} {
		if got := OutputError(output); got != want {
			t.Fatalf("OutputError(%q) = %q, want %q", output, got, want)
		}
	}
}

func TestSilenceToolCompletionIsHistoryOnly(t *testing.T) {
	input := ExternalInput(ConversationInput{Source: "shell", Record: ConversationRecord{}}, json.RawMessage(`{"silence_followup":true,"reply_to":"検証AI"}`))
	if input.ModelShouldRespond || !input.External || input.Metadata["context"] != `{"reply_to":"検証AI"}` {
		t.Fatal(input)
	}
	if !ExternalInput(ConversationInput{Source: "shell", Record: ConversationRecord{}}, nil).ModelShouldRespond {
		t.Fatal("通常のシェル結果は応答を求める")
	}
}
