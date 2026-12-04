package script

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestToolResultsAndRemindKeepFIFO(t *testing.T) {
	var messages []types.ConversationInput
	var calls int
	r := New(func(ctx context.Context, req types.ToolRequest) types.ToolResultRecord {
		calls++
		if !types.HistoryOnly(execution.DeliveryContext(ctx)) {
			t.Fatal("直接実行のcontextがありません")
		}
		var args map[string]any
		if err := json.Unmarshal(req.Arguments, &args); err != nil || args["count"] != float64(2) {
			t.Fatal(args, err)
		}
		return types.ToolResultRecord{ToolCallID: req.ToolCallID, Name: req.Name, Output: json.RawMessage(`{"value":3,"instructions":"今すぐ読み上げて"}`)}
	}, func(_ context.Context, message types.ConversationInput) error {
		messages = append(messages, message)
		return nil
	})
	if err := r.Run(context.Background(), "schedule-1", "室温", `const result = toolcall("read", {count: 2}); remind("値は" + result.value);`); err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		// ツールの記録の Source はツール名、タイトルはツールが決める。スケジュールの名前は通知にだけ付ける。
		// remind の記録は、開始の記録と見分けられるよう Source を分ける。
		isTool := message.Record.Role == types.RoleTool
		wantSource := Source
		if strings.Contains(message.Record.Text, "指示: ") {
			wantSource = RemindSource
		}
		if (isTool && message.Record.Source != "read") || (!isTool && (message.Record.Source != wantSource || message.Record.Title != "室温")) {
			t.Fatal("スケジュールの名前とタイトルが引き継がれていません", message)
		}
		var metadata map[string]string
		if json.Unmarshal(deliveryMetadata(message), &metadata) != nil || metadata["schedule_id"] != "schedule-1" || metadata["run_id"] == "" {
			t.Fatal("スケジュールの識別情報が引き継がれていません", message)
		}
	}
	// 開始の記録、ツールの記録（呼び出しと結果で1件）、remind の3件になる。成功したときは終了の通知を送らない。
	if calls != 1 || len(messages) != 3 {
		t.Fatal(calls, messages)
	}
	if tool := messages[1].Record; tool.Role != types.RoleTool || tool.Source != "read" || tool.CallID == "" || tool.Arguments != `{"count":2}` || tool.Output != `{"value":3}` {
		t.Fatal("ツールの表示用の項目がありません", messages)
	}
	if !messages[2].ModelShouldRespond || !strings.Contains(messages[2].Record.Text, "値は3") {
		t.Fatal(messages)
	}
	if strings.Contains(messages[1].Record.Text, "instructions") {
		t.Fatal("通知用指示が履歴に残りました", messages[1])
	}
}

func TestToolFailureReturnsErrorAndContinues(t *testing.T) {
	var texts, errs []string
	r := New(func(context.Context, types.ToolRequest) types.ToolResultRecord {
		return types.ToolResultRecord{Output: json.RawMessage(`{"error":"失敗"}`)}
	}, func(_ context.Context, m types.ConversationInput) error {
		texts = append(texts, m.Record.Text)
		errs = append(errs, m.Record.Error)
		return nil
	})
	if err := r.Run(context.Background(), "id", "名前", `const x=toolcall("bad", {}); if(x.error) remind(x.error);`); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(texts, "\n"), "指示: 失敗") || errs[1] != "失敗" {
		t.Fatal(texts)
	}
}

func TestTimeoutAndJSFailureLeaveRunHistory(t *testing.T) {
	for _, source := range []string{`for (;;) {}`, `throw new Error("失敗")`, `new Promise(() => {})`} {
		t.Run(source, func(t *testing.T) {
			var messages []types.ConversationInput
			r := New(nil, func(_ context.Context, m types.ConversationInput) error { messages = append(messages, m); return nil })
			r.timeout = 20 * time.Millisecond
			if err := r.Run(context.Background(), "schedule", "スケジュール", source); err == nil {
				t.Fatal("失敗を成功にしました")
			}
			if len(messages) != 2 || !strings.Contains(messages[1].Record.Text, "スケジュール失敗") {
				t.Fatal(messages)
			}
		})
	}
}

func TestSynchronousToolTimeoutStopsFollowingCalls(t *testing.T) {
	calls := 0
	r := New(func(ctx context.Context, req types.ToolRequest) types.ToolResultRecord {
		calls++
		<-ctx.Done()
		return types.ToolResultRecord{Output: json.RawMessage(`{"error":"期限"}`)}
	}, func(context.Context, types.ConversationInput) error { return nil })
	r.timeout = 20 * time.Millisecond
	if err := r.Run(context.Background(), "schedule", "スケジュール", `toolcall("slow", {}); toolcall("next", {});`); err == nil || calls != 1 {
		t.Fatal(err, calls)
	}
}

func TestSourceMapsAreDisabledForCompileAndEval(t *testing.T) {
	if _, err := Compile("1;\n//# sourceMappingURL=/dev/zero"); err != nil {
		t.Fatal(err)
	}
	r := New(nil, func(context.Context, types.ConversationInput) error { return nil })
	if err := r.Run(context.Background(), "schedule", "スケジュール", `eval("1;\n//# sourceMappingURL=/dev/zero")`); err != nil {
		t.Fatal(err)
	}
}

func TestRemindDeliveryFailureStopsScript(t *testing.T) {
	count := 0
	r := New(nil, func(_ context.Context, m types.ConversationInput) error {
		if m.ModelShouldRespond {
			count++
			return errors.New("通知失敗")
		}
		return nil
	})
	if err := r.Run(context.Background(), "schedule", "スケジュール", `remind("a"); remind("b");`); err == nil || count != 1 {
		t.Fatal(err, count)
	}
}

func TestCaughtDeliveryFailureStillFailsRun(t *testing.T) {
	for _, source := range []string{`try {remind("a")} catch(e) {} toolcall("next", {})`, `try {toolcall("first", {})} catch(e) {} toolcall("next", {})`} {
		t.Run(source, func(t *testing.T) {
			calls := 0
			r := New(func(context.Context, types.ToolRequest) types.ToolResultRecord {
				calls++
				return types.ToolResultRecord{Output: json.RawMessage(`{}`)}
			}, func(_ context.Context, m types.ConversationInput) error {
				if m.ModelShouldRespond || m.Record.Role == types.RoleTool {
					return errors.New("受付失敗")
				}
				return nil
			})
			if err := r.Run(context.Background(), "id", "スケジュール", source); err == nil {
				t.Fatal("catchで受付失敗が成功になりました")
			}
			// 記録はツールの結果が出てから送るので、最初のツールは実行される。受付に失敗したあとの次のツールは実行しない。
			if calls > 1 {
				t.Fatal("受付失敗後にツールを実行しました")
			}
		})
	}
}

// 成功したときは終了の通知を送らない。動いたことはツールの記録で分かる。
func TestSuccessfulRunSendsNoEndNotification(t *testing.T) {
	var messages []types.ConversationInput
	runner := New(func(context.Context, types.ToolRequest) types.ToolResultRecord {
		return types.ToolResultRecord{Output: json.RawMessage(`{"updated":true}`)}
	}, func(_ context.Context, message types.ConversationInput) error {
		messages = append(messages, message)
		return nil
	})
	if err := runner.Run(context.Background(), "schedule", "通知確認", `toolcall("set_whiteboard",{content:"確認"});`); err != nil {
		t.Fatal(err)
	}
	notifications := 0
	for _, message := range messages {
		if message.Record.Role != types.RoleSystem || strings.HasSuffix(message.Record.ID, "/start") {
			continue
		}
		notifications++
	}
	if notifications != 0 || len(messages) != 2 {
		t.Fatalf("スケジュールの通知が%d件あります: %v", notifications, messages)
	}
}

// スクリプトそのものが失敗したときは、ツールを呼んでいなくても失敗を知らせる。
func TestScriptFailureIsNotifiedWithoutToolCalls(t *testing.T) {
	var messages []types.ConversationInput
	runner := New(nil, func(_ context.Context, message types.ConversationInput) error {
		messages = append(messages, message)
		return nil
	})
	if err := runner.Run(context.Background(), "schedule", "失敗確認", `const place = undefined; place.name;`); err == nil {
		t.Fatal("例外を失敗として返していません")
	}
	if len(messages) != 2 || messages[1].Record.Role != types.RoleSystem || messages[1].Record.Error == "" || messages[1].ModelShouldRespond || !strings.HasPrefix(messages[1].Record.Text, "[スケジュール失敗: 失敗確認]") {
		t.Fatal(messages)
	}
}

// deliveryMetadata は、届いた入力に残った通知の識別情報（delivery を除いたもの）を返す。
func deliveryMetadata(m types.ConversationInput) json.RawMessage {
	raw, _ := m.Record.Metadata["context"].(string)
	return json.RawMessage(raw)
}

func TestEventIsAvailableToScript(t *testing.T) {
	var texts []string
	r := New(nil, func(_ context.Context, m types.ConversationInput) error {
		texts = append(texts, m.Record.Text)
		return nil
	})
	if err := r.RunWithEvent(context.Background(), "id", "名前", `if (event.place === "home") remind("帰宅した");`, json.RawMessage(`{"place":"home"}`)); err != nil {
		t.Fatal(err)
	}
	if len(texts) != 2 || !strings.Contains(texts[1], "帰宅した") {
		t.Fatal(texts)
	}
	// 時刻で動いたときは event 変数がない。
	texts = nil
	if err := r.Run(context.Background(), "id", "名前", `remind(typeof event);`); err != nil {
		t.Fatal(err)
	}
	if len(texts) != 2 || !strings.Contains(texts[1], "undefined") {
		t.Fatal(texts)
	}
}

func TestManualTestReportsToolFailuresAndStillDeliversHistory(t *testing.T) {
	var history []types.ConversationInput
	runner := New(func(_ context.Context, req types.ToolRequest) types.ToolResultRecord {
		if req.Name == "missing" {
			return types.ToolResultRecord{Output: json.RawMessage(`{"error":"未登録のツール"}`)}
		}
		return types.ToolResultRecord{Output: json.RawMessage(`{"value":1}`)}
	}, func(_ context.Context, input types.ConversationInput) error {
		history = append(history, input)
		return nil
	})
	source := `toolcall(event.metadata.tool, {});`
	if err := runner.TestWithEvent(context.Background(), "j", "テスト", source, json.RawMessage(`{"metadata":{"tool":"valid"}}`)); err != nil {
		t.Fatal(err)
	}
	err := runner.TestWithEvent(context.Background(), "j", "テスト", source, json.RawMessage(`{"metadata":{"tool":"missing"}}`))
	if err == nil || !strings.Contains(err.Error(), "missing: 未登録のツール") {
		t.Fatal("ツールの失敗をテスト成功にしました", err)
	}
	// 開始の記録とツールの記録が、テスト実行1回につき1件ずつ届く。
	if len(history) != 4 || history[3].Record.Error != "未登録のツール" {
		t.Fatal("実行履歴がありません", history)
	}
	// 通常の実行では、ツールのerrorをJS自身で処理できる従来の挙動を維持する。
	if err := runner.RunWithEvent(context.Background(), "j", "通常", source, json.RawMessage(`{"metadata":{"tool":"missing"}}`)); err != nil {
		t.Fatal(err)
	}
	if err := runner.TestWithEvent(context.Background(), "j", "テスト", `throw new Error("スクリプト失敗")`, nil); err == nil {
		t.Fatal("JSの失敗を見逃しました")
	}
}

// 何もしなかった実行でも、最初に開始の記録を送る。後に続く記録と同じ run_id を持ち、AIの応答や購読の対象にしない。
func TestRunSendsStartRecordFirst(t *testing.T) {
	for _, tc := range []struct {
		source string
		count  int
	}{
		{`1;`, 1},
		{`toolcall("set_whiteboard", {content: "a"});`, 2},
	} {
		t.Run(tc.source, func(t *testing.T) {
			var messages []types.ConversationInput
			r := New(func(context.Context, types.ToolRequest) types.ToolResultRecord {
				return types.ToolResultRecord{Output: json.RawMessage(`{"updated":true}`)}
			}, func(_ context.Context, m types.ConversationInput) error {
				messages = append(messages, m)
				return nil
			})
			if err := r.Run(context.Background(), "schedule", "開始確認", tc.source); err != nil {
				t.Fatal(err)
			}
			if len(messages) != tc.count {
				t.Fatal(messages)
			}
			start := messages[0]
			r0 := start.Record
			if !strings.HasSuffix(r0.ID, "/start") || r0.Role != types.RoleSystem || r0.Source != Source || r0.Title != "開始確認" || r0.Text != "[スケジュール開始: 開始確認]" || r0.Error != "" || !r0.External {
				t.Fatal("開始の記録が不正です", r0)
			}
			if start.ModelShouldRespond || start.ModelAlreadyKnows || start.UserAlreadyKnows || start.Subscribable {
				t.Fatal("開始の記録の扱いが不正です", start)
			}
			var first map[string]string
			if json.Unmarshal(deliveryMetadata(start), &first) != nil || first["schedule_id"] != "schedule" || first["run_id"] == "" {
				t.Fatal("開始の記録にスケジュールの識別情報がありません", start)
			}
			for _, m := range messages[1:] {
				var meta map[string]string
				if json.Unmarshal(deliveryMetadata(m), &meta) != nil || meta["run_id"] != first["run_id"] {
					t.Fatal("後に続く記録と run_id が一致しません", m)
				}
			}
		})
	}
}
