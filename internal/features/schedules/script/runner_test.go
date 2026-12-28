package script_test

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/reminders"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/features/screencapture"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"path/filepath"
	"reflect"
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
func setup(t *testing.T, body string) (*script.Runner, string, *[]types.ConversationInput) {
	t.Helper()
	var messages []types.ConversationInput
	deliver := func(_ context.Context, input types.ConversationInput) error {
		messages = append(messages, input)
		return nil
	}
	store, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	action, err := store.Save("", actions.Spec{Name: "fixture", Description: "確認", ShortDescription: "確認", Parameters: json.RawMessage(`{"type":"object","properties":{"event":{"type":"object"}},"required":["event"],"additionalProperties":false}`), Script: body})
	if err != nil {
		t.Fatal(err)
	}
	runtime := &actions.Runtime{Store: store, Deliver: deliver}
	handlers := map[string]tools.Handler{
		"read": handler{"read", func(_ context.Context, args map[string]any) (map[string]any, error) {
			return map[string]any{"value": args["count"], "instructions": "読上げ"}, nil
		}},
		"bad":            handler{"bad", func(context.Context, map[string]any) (map[string]any, error) { return nil, errors.New("失敗") }},
		"remind":         &reminders.Tool{Deliver: deliver},
		"capture_camera": screencapture.Tool{Feature: display.Camera}, "capture_screen": screencapture.Tool{},
	}
	for _, h := range runtime.Handlers() {
		handlers[h.Name()] = h
	}
	runtime.Names = func() []string {
		return []string{"read", "bad", "remind", "fixture", "capture_camera", "capture_screen"}
	}
	executor := execution.New(handlers)
	runtime.Execute, runtime.Title = executor.Execute, executor.Title
	r := script.New(executor.Execute, deliver).WithTitle(executor.Title).WithActions(func(id string) (actions.Action, error) { return actions.ScheduledAction(runtime.List(), id) })
	return r, action.ID, &messages
}

var clock = json.RawMessage(`{"source":"schedule","title":"","text":"","metadata":{},"created_at":"2026-12-24T20:00:00+09:00"}`)

func TestDirectActionsAndRemindKeepOrder(t *testing.T) {
	r, id, messages := setup(t, `const result=read({count:2}); remind({text:"値は"+result.value}); return {};`)
	if err := r.Run(context.Background(), "s1", id, clock, false); err != nil {
		t.Fatal(err)
	}
	var sources, titles []string
	for _, m := range *messages {
		sources = append(sources, m.Source)
		titles = append(titles, m.Title)
		if !m.RetainTitleOnly || m.UserAlreadyKnows != (m.Role == types.RoleTool) {
			t.Fatal(m)
		}
	}
	if !reflect.DeepEqual(sources, []string{"schedule", "read", "remind", "remind", "fixture"}) || !reflect.DeepEqual(titles, []string{"スケジュール開始：確認", "read", "リマインダー：確認", "remind", "fixture: 確認"}) {
		t.Fatal(sources, titles)
	}
	if (*messages)[1].ModelShouldRespond || strings.Contains((*messages)[1].TextRecord().Text, "instructions") {
		t.Fatal((*messages)[1])
	}
	if !(*messages)[2].ModelShouldRespond || !strings.Contains((*messages)[2].TextRecord().Text, "値は2") {
		t.Fatal((*messages)[2])
	}
}
func TestFailuresAndEvent(t *testing.T) {
	for _, source := range []string{`throw new Error("失敗")`, `new Promise(() => {})`, `toolcall("read",{})`, `remind("旧形式")`, `read(null)`} {
		r, id, messages := setup(t, source)
		if err := r.Run(context.Background(), "s", id, clock, false); err == nil {
			t.Fatal(source)
		}
		if (*messages)[len(*messages)-1].Error == "" {
			t.Fatal(*messages)
		}
	}
	r, id, messages := setup(t, `read({count:args.event.metadata.value}); return {};`)
	if err := r.Run(context.Background(), "s", id, json.RawMessage(`{"metadata":{"value":7}}`), false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains((*messages)[1].TextRecord().Text, `"value":7`) {
		t.Fatal(*messages)
	}
	if err := r.Run(context.Background(), "s", "deleted", clock, false); err == nil {
		t.Fatal("削除済みアクションを実行")
	}
	if err := r.Run(context.Background(), "s", id, nil, false); err == nil {
		t.Fatal("eventのない実行を受理")
	}
}
func TestHandledToolFailureOnlyFailsTestExecution(t *testing.T) {
	r, id, _ := setup(t, `const out=bad({}); if(out.error) read({count:1}); return {};`)
	if err := r.Run(context.Background(), "s", id, clock, false); err != nil {
		t.Fatal(err)
	}
	if err := r.Run(context.Background(), "s", id, clock, true); err == nil {
		t.Fatal("テスト実行が失敗を見落としました")
	}
}
func TestDeadlineAndDeliveryFailure(t *testing.T) {
	r, id, _ := setup(t, `while(true){}`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := r.Run(ctx, "s", id, clock, false); err == nil {
		t.Fatal("期限で停止しませんでした")
	}
	r = script.New(nil, func(context.Context, types.ConversationInput) error { return errors.New("送信失敗") })
	if err := r.Run(context.Background(), "s", id, clock, false); err == nil || !strings.Contains(err.Error(), "送信失敗") {
		t.Fatal(err)
	}
}

func TestScheduledActionsCannotCaptureImages(t *testing.T) {
	for _, name := range []string{"capture_camera", "capture_screen"} {
		r, id, messages := setup(t, "return "+name+"({});")
		if err := r.Run(t.Context(), "scheduled", id, clock, false); err == nil || !strings.Contains(err.Error(), "本人の有効な会話") {
			t.Fatalf("%s: %v", name, err)
		}
		found := false
		for _, m := range *messages {
			if m.Source == name && strings.Contains(m.Error, "本人の有効な会話") {
				found = true
			}
		}
		if !found {
			t.Fatal("拒否が履歴に残っていない", name)
		}
	}
}
