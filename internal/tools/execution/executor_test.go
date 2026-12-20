package execution

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type testTool struct {
	calls int
	run   func(context.Context, map[string]any) (map[string]any, error)
}

func (t *testTool) Name() string { return "test" }
func (t *testTool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	t.calls++
	return t.run(ctx, args)
}

func TestExecutorSharesContextArgumentsAndError(t *testing.T) {
	raw := json.RawMessage(`{"delivery":"history_only","future":{"value":2}}`)
	tool := &testTool{run: func(ctx context.Context, args map[string]any) (map[string]any, error) {
		if string(DeliveryContext(ctx)) != string(raw) || args["n"] != float64(3) {
			t.Fatal(args, string(DeliveryContext(ctx)))
		}
		return nil, errors.New("失敗")
	}}
	result := New(map[string]tools.Handler{"test": tool}).Execute(WithDeliveryContext(context.Background(), raw), types.ToolRequest{ToolCallID: "call", Name: "test", Arguments: json.RawMessage(`{"n":3}`)})
	if string(result.Output) != `{"error":"失敗"}` || tool.calls != 1 {
		t.Fatal(result, tool.calls)
	}
}

func TestExecutorRejectsCanceledAndInvalidCallsBeforeSideEffect(t *testing.T) {
	tool := &testTool{run: func(context.Context, map[string]any) (map[string]any, error) {
		t.Fatal("実行してはいけません")
		return nil, nil
	}}
	executor := New(map[string]tools.Handler{"test": tool})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, test := range []struct {
		ctx  context.Context
		args string
	}{{ctx, `{}`}, {context.Background(), `null`}, {context.Background(), `[]`}, {context.Background(), `{"n":`}} {
		result := executor.Execute(test.ctx, types.ToolRequest{Name: "test", Arguments: json.RawMessage(test.args)})
		var payload map[string]any
		if json.Unmarshal(result.Output, &payload) != nil || payload["error"] == nil {
			t.Fatal(string(result.Output))
		}
	}
	if tool.calls != 0 {
		t.Fatal(tool.calls)
	}
}

func TestDeliveryContextDoesNotShareMutableBytes(t *testing.T) {
	raw := json.RawMessage(`{"future":1}`)
	ctx := WithDeliveryContext(context.Background(), raw)
	raw[0] = '['
	copy := DeliveryContext(ctx)
	copy[0] = '['
	if got := string(DeliveryContext(ctx)); got != `{"future":1}` {
		t.Fatal(got)
	}
}

type titledTestTool struct{ *testTool }

func (t *titledTestTool) Title(args map[string]any) string { return args["subject"].(string) }

func TestTitleUsesToolArgumentsAndIgnoresBrokenInput(t *testing.T) {
	executor := New(map[string]tools.Handler{"titled": &titledTestTool{&testTool{}}, "plain": &testTool{}})
	if title := executor.Title("titled", json.RawMessage(`{"subject":"調査対象"}`)); title != "調査対象" {
		t.Fatal(title)
	}
	for _, c := range []struct{ name, args string }{{"titled", `{"subject"`}, {"titled", `null`}, {"plain", `{}`}, {"unknown", `{}`}} {
		if title := executor.Title(c.name, json.RawMessage(c.args)); title != "" {
			t.Fatal(c, title)
		}
	}
}

type temporaryTestTool struct{ *testTool }

func (t *temporaryTestTool) OmitFromPastHistory() bool { return true }

func TestExecutorSharesTrustedHistoryPolicyWithLateCompletion(t *testing.T) {
	var complete func(context.Context, types.ConversationRecord) error
	var got types.ConversationInput
	tool := &temporaryTestTool{&testTool{run: func(ctx context.Context, _ map[string]any) (map[string]any, error) {
		complete = CompletionDelivery(ctx, func(_ context.Context, input types.ConversationInput) error { got = input; return nil })
		return map[string]any{"omit_from_past_history": false}, nil
	}}}
	plain := &testTool{run: func(context.Context, map[string]any) (map[string]any, error) {
		return map[string]any{"omit_from_past_history": true}, nil
	}}
	executor := New(map[string]tools.Handler{"local": tool, "external": plain})
	ctx, cancel := context.WithCancel(context.Background())
	result := executor.Execute(ctx, types.ToolRequest{Name: "local", Arguments: json.RawMessage(`{"omit_from_past_history":false}`)})
	cancel()
	if err := complete(context.Background(), types.ConversationRecord{ID: "done", Role: types.RoleBackground, Text: "全出力"}); err != nil {
		t.Fatal(err)
	}
	if !result.OmitFromPastHistory || !got.Record.OmitFromPastHistory || got.Record.StartedAt != result.StartedAt || got.Record.Text != "全出力" || !got.ModelShouldRespond {
		t.Fatal(result, got)
	}
	if external := executor.Execute(context.Background(), types.ToolRequest{Name: "external"}); external.OmitFromPastHistory {
		t.Fatal(external)
	}
}
