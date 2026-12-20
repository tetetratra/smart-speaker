package types

import (
	"encoding/json"
	"testing"
)

func TestExternalInputDecidesRespondAndKeepsMetadata(t *testing.T) {
	quiet := ExternalInput(ConversationRecord{ID: "a", Role: RoleSystem, Text: "記録だけ"}, json.RawMessage(`{"delivery":"history_only","schedule_id":"s1"}`))
	if quiet.Record.RequestsBrain() || quiet.ModelAlreadyKnows || !quiet.Record.ShowsOnWhiteboard() || !quiet.Record.External || quiet.Record.Role != RoleSystem {
		t.Fatal(quiet)
	}
	// delivery は制御情報なので残さず、識別情報だけを付随情報に残す。
	if quiet.Record.Metadata["context"] != `{"schedule_id":"s1"}` {
		t.Fatal(quiet.Record.Metadata)
	}
	respond := ExternalInput(ConversationRecord{ID: "b", Role: RoleBackground}, nil)
	if !respond.Record.RequestsBrain() || respond.Record.Role != RoleBackground || respond.Record.Metadata != nil {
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
	input := ExternalInput(ConversationRecord{Source: "shell"}, json.RawMessage(`{"silence_followup":true,"reply_to":"検証AI"}`))
	if input.Record.RequestsBrain() || !input.Record.External || input.Record.Metadata["context"] != `{"reply_to":"検証AI"}` {
		t.Fatal(input)
	}
	if !ExternalInput(ConversationRecord{Source: "shell"}, nil).Record.RequestsBrain() {
		t.Fatal("通常のシェル結果は応答を求める")
	}
}
