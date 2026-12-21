package script_test

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/tetetratra/smart-speaker/internal/features/reminders"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"strings"
	"testing"
	"time"
)

type handler struct {
	name string
	run  func(context.Context, map[string]any) (map[string]any, error)
}

func (h handler) Name() string { return h.name }
func (h handler) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	return h.run(ctx, args)
}
func setup(t *testing.T) (*script.Runner, *[]types.ConversationInput) {
	t.Helper()
	var messages []types.ConversationInput
	deliver := func(_ context.Context, input types.ConversationInput) error {
		messages = append(messages, input)
		return nil
	}
	reminder := &reminders.Tool{Deliver: deliver}
	handlers := map[string]tools.Handler{
		"read": handler{"read", func(_ context.Context, args map[string]any) (map[string]any, error) {
			return map[string]any{"value": args["count"], "instructions": "読上げ"}, nil
		}},
		"bad":    handler{"bad", func(context.Context, map[string]any) (map[string]any, error) { return nil, errors.New("失敗") }},
		"remind": reminder,
	}
	executor := execution.New(handlers)
	r := script.New(executor.Execute, deliver).WithNames(func() []string { return []string{"read", "bad", "remind"} })
	return r, &messages
}
func TestDirectActionsAndRemindKeepOrder(t *testing.T) {
	r, messages := setup(t)
	if err := r.Run(context.Background(), "s1", "確認", `const result=read({count:2}); remind({text:"値は"+result.value});`); err != nil {
		t.Fatal(err)
	}
	if len(*messages) != 4 {
		t.Fatal(*messages)
	}
	sources := []string{"schedule", "read", "remind", "remind"}
	titles := []string{"スケジュール開始：確認", "read", "リマインダー：確認", "remind"}
	for i, message := range *messages {
		if message.Record.Source != sources[i] || message.Record.Title != titles[i] || !message.Record.RetainTitleOnly {
			t.Fatal(message)
		}
		var meta map[string]any
		if err := json.Unmarshal([]byte(message.Record.Metadata["context"].(string)), &meta); err != nil {
			t.Fatal(err)
		}
		if meta["schedule_id"] != "s1" || meta["run_id"] == nil {
			t.Fatal(meta)
		}
	}
	if (*messages)[1].ModelShouldRespond || strings.Contains((*messages)[1].Record.Output, "instructions") {
		t.Fatal((*messages)[1])
	}
	if !(*messages)[2].ModelShouldRespond || !strings.Contains((*messages)[2].Record.Text, "値は2") {
		t.Fatal((*messages)[2])
	}
	if (*messages)[3].ModelShouldRespond {
		t.Fatal((*messages)[3])
	}
}
func TestFailuresAndEvent(t *testing.T) {
	for _, source := range []string{`throw new Error("失敗")`, `new Promise(() => {})`, `toolcall("read",{})`, `remind("旧形式")`, `read(null)`} {
		r, messages := setup(t)
		if err := r.Run(context.Background(), "s", "確認", source); err == nil {
			t.Fatal(source)
		}
		if (*messages)[len(*messages)-1].Record.Error == "" {
			t.Fatal(*messages)
		}
	}
	r, messages := setup(t)
	if err := r.RunWithEvent(context.Background(), "s", "記録", `read({count:event.metadata.value});`, json.RawMessage(`{"metadata":{"value":7}}`)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains((*messages)[1].Record.Output, `"value":7`) {
		t.Fatal(*messages)
	}
}
func TestHandledToolFailureOnlyFailsTestExecution(t *testing.T) {
	r, _ := setup(t)
	if err := r.Run(context.Background(), "s", "確認", `const out=bad({}); if(out.error) read({count:1});`); err != nil {
		t.Fatal(err)
	}
	if err := r.TestWithEvent(context.Background(), "s", "確認", `bad({}); read({count:1});`, nil); err == nil {
		t.Fatal("テスト実行が失敗を見落としました")
	}
}
func TestDeadlineAndDeliveryFailure(t *testing.T) {
	r, _ := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := r.Run(ctx, "s", "期限", `while(true){}`); err == nil {
		t.Fatal("期限で停止しませんでした")
	}
	r = script.New(nil, func(context.Context, types.ConversationInput) error { return errors.New("送信失敗") })
	if err := r.Run(context.Background(), "s", "送信", `throw new Error("未実行")`); err == nil || !strings.Contains(err.Error(), "送信失敗") {
		t.Fatal(err)
	}
}
