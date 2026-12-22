package realtime

import (
	"github.com/tetetratra/smart-speaker/internal/types"
	"strings"
	"testing"
)

func testInput(id, text string) types.ConversationInput {
	return types.ConversationInput{ID: id, Role: types.RoleUserPost, Source: types.TextInputSource, Record: types.ConversationRecord{Text: text}, ConversationFlags: types.ConversationFlags{RealtimeContext: true}}
}
func TestDecisionHistoryAllowsOnlyCurrentUserConversations(t *testing.T) {
	s := newTestStage(t)
	s.cfg.History = newTestHistory(t)
	for _, r := range []types.ConversationInput{
		testInput("old", "前のセッション"),
		{ID: "start", Source: types.SessionStartSource, Role: types.RoleSystem, Record: types.ConversationRecord{Text: "session"}},
		{ID: "sensor", Source: "sensor", Role: types.RoleSystem, Record: types.ConversationRecord{Text: "センサー通知"}},
		{ID: "external", Source: "http", Role: types.RoleUserPost, Record: types.ConversationRecord{Text: "他のAI"}},
		{ID: "tool", Source: "tool", Role: types.RoleTool, Record: types.ConversationRecord{Text: "ツール結果"}},
		testInput("new", "本人の文字投稿"),
		{ID: "voice", Source: types.RealtimeSource, Role: types.RoleUser, Record: types.ConversationRecord{Text: "本人の発話"}},
		{ID: "reply", Source: types.RealtimeSource, Role: types.RoleAgent, Record: types.ConversationRecord{Text: "会話の返答"}},
	} {
		if err := s.cfg.History.Append(r); err != nil {
			t.Fatal(err)
		}
	}
	text := s.decisionHistory()
	for _, want := range []string{"本人の文字投稿", "本人の発話", "会話の返答"} {
		if !strings.Contains(text, want) {
			t.Fatal(text)
		}
	}
	for _, bad := range []string{"前のセッション", "センサー通知", "他のAI", "ツール結果"} {
		if strings.Contains(text, bad) {
			t.Fatal(text)
		}
	}
	noCommand(t, s)
}
