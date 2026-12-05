// Package script はスケジュール用の同期JavaScriptを実行する。
package script

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

const Source = "schedule"

// RemindSource は、remind が会話へ流す記録の Source。画面の見出しで、開始の記録などと見分けられるようにする。
const RemindSource = "remind"

const MaxDuration = 30 * time.Second

type Runner struct {
	execute func(context.Context, types.ToolRequest) types.ToolResultRecord
	title   func(string, json.RawMessage) string
	deliver func(context.Context, types.ConversationInput) error
	timeout time.Duration
}

func New(execute func(context.Context, types.ToolRequest) types.ToolResultRecord, deliver func(context.Context, types.ConversationInput) error) *Runner {
	return &Runner{execute: execute, deliver: deliver, timeout: MaxDuration}
}

// WithTitle は、ツールの呼び出しを記録するときに画面に出すタイトルを作る関数を設定する。
func (r *Runner) WithTitle(title func(name string, arguments json.RawMessage) string) *Runner {
	r.title = title
	return r
}

func (r *Runner) toolTitle(name string, arguments json.RawMessage) string {
	if r.title == nil {
		return ""
	}
	return r.title(name, arguments)
}

// Compile はファイルやURLからsource mapを読み込まずに構文を検証する。
func Compile(source string) (*goja.Program, error) {
	tree, err := parser.ParseFile(nil, "schedule.js", source, 0, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, err
	}
	return goja.CompileAST(tree, false)
}

// Run は非同期ツールの最終結果を待たず、同期部分だけを制限時間内に実行する。
func (r *Runner) Run(parent context.Context, id, name, source string) error {
	return r.RunWithEvent(parent, id, name, source, nil)
}

// TestWithEvent は実際にツールを実行し、JSが継続した場合もツールの失敗を呼び出し元へ返す。
func (r *Runner) TestWithEvent(ctx context.Context, id, name, source string, event json.RawMessage) error {
	tester := *r
	var failures []error
	tester.execute = func(ctx context.Context, req types.ToolRequest) types.ToolResultRecord {
		result := types.ToolResultRecord{Output: json.RawMessage(`{"error":"ツールの実行経路がありません"}`)}
		if r.execute != nil {
			result = r.execute(ctx, req)
		}
		if message := types.OutputError(string(result.Output)); message != "" {
			failures = append(failures, fmt.Errorf("%s: %s", req.Name, message))
		}
		return result
	}
	if err := tester.RunWithEvent(ctx, id, name, source, event); err != nil {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

// RunWithEvent は Run と同じく実行し、イベントで動いたときはその中身（JSON）を JS の event 変数で渡す。
func (r *Runner) RunWithEvent(parent context.Context, id, name, source string, event json.RawMessage) (runErr error) {
	runID := uuid.NewString()
	var deliveryErr error
	metadata := map[string]string{"delivery": "history_only", "schedule_id": id, "run_id": runID}
	publish := func(ctx context.Context, record types.ConversationRecord, meta map[string]string) error {
		if r.deliver == nil {
			return fmt.Errorf("履歴の送信経路がありません")
		}
		raw, _ := json.Marshal(meta)
		record.ID = runID + "/" + record.ID
		if record.Source == "" {
			record.Source = Source
		}
		err := r.deliver(ctx, types.ExternalInput(record, raw))
		if err != nil && deliveryErr == nil {
			deliveryErr = err
		}
		return err
	}
	// 実行のたびに、まず開始を会話へ記録する。後に続くツールの記録などと同じ run_id を持つ。
	// 何もしなかった実行でも記録する（条件に合わなかったことも追えるように、例外は作らない）。
	_ = publish(parent, types.ConversationRecord{ID: "start", Role: types.RoleSystem, Title: name, Text: "[スケジュール開始: " + name + "]"}, metadata)
	// スクリプトそのものが失敗したとき（構文エラー・例外・打ち切りなど）だけ、失敗を会話へ知らせる。
	// 成功したときは終了の記録を出さない（開始の記録と、remind やツールの記録で動いたことが分かるため）。
	// ツールの失敗はツールの結果の error で分かり、スクリプトは続くので、ここには来ない。
	defer func() {
		if runErr == nil {
			return
		}
		text := "[スケジュール失敗: " + name + "] " + runErr.Error()
		_ = publish(parent, types.ConversationRecord{ID: "end", Role: types.RoleSystem, Title: name, Text: text, Error: runErr.Error()}, metadata)
	}()
	program, err := Compile(source)
	if err != nil {
		return fmt.Errorf("スクリプトの構文: %w", err)
	}
	ctx, cancel := context.WithTimeout(parent, r.timeout)
	defer cancel()
	vm := goja.New()
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	// スケジュールは同期JSだけを扱い、Promise APIは提供しない。
	_ = vm.Set("Promise", goja.Undefined())
	if len(event) > 0 {
		var value any
		if err := json.Unmarshal(event, &value); err != nil {
			return fmt.Errorf("イベントの中身をJSONとして解釈できません: %w", err)
		}
		_ = vm.Set("event", value)
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt(ctx.Err())
		case <-done:
		}
	}()
	check := func() {
		if deliveryErr != nil {
			panic(vm.NewGoError(deliveryErr))
		}
		if err := ctx.Err(); err != nil {
			panic(vm.NewGoError(err))
		}
	}
	_ = vm.Set("toolcall", func(call goja.FunctionCall) goja.Value {
		check()
		name, ok := call.Argument(0).Export().(string)
		if !ok || strings.TrimSpace(name) == "" {
			return vm.ToValue(map[string]any{"error": "ツール名を文字列で指定してください"})
		}
		var args map[string]any
		raw, err := json.Marshal(call.Argument(1).Export())
		if err != nil || json.Unmarshal(raw, &args) != nil || args == nil {
			return vm.ToValue(map[string]any{"error": "引数をJSONオブジェクトで指定してください"})
		}
		callID := uuid.NewString()
		meta := map[string]string{"delivery": "history_only", "schedule_id": id, "run_id": runID, "call_id": callID, "tool_name": name}
		deliveryContext, _ := json.Marshal(meta)
		req := types.ToolRequest{ToolCallID: callID, Name: name, Arguments: raw}
		result := types.ToolResultRecord{ToolCallID: callID, Name: name, Output: json.RawMessage(`{"error":"ツールの実行経路がありません"}`)}
		if r.execute != nil {
			result = r.execute(execution.WithDeliveryContext(ctx, deliveryContext), req)
		}
		var out map[string]any
		if json.Unmarshal(result.Output, &out) != nil || out == nil {
			out = map[string]any{"error": "ツールの戻り値をJSONとして解釈できません"}
		}
		// 画面とJSには元の結果を返し、会話履歴へは通知用の指示を持ち込まない。
		historyOut := make(map[string]any, len(out))
		for key, value := range out {
			if key != "instructions" {
				historyOut[key] = value
			}
		}
		historyRaw, _ := json.Marshal(historyOut)
		// 呼び出しと結果は、結果が出たときに1件の記録にする。
		if err := publish(parent, types.ConversationRecord{ID: "tool/" + callID, Role: types.RoleTool, Text: name + ": " + string(raw) + " → " + string(historyRaw),
			Source: name, Title: r.toolTitle(name, raw), CallID: callID, Arguments: string(raw), Output: string(historyRaw), Error: types.OutputError(string(historyRaw))}, meta); err != nil {
			panic(vm.NewGoError(err))
		}
		check()
		return vm.ToValue(out)
	})
	_ = vm.Set("remind", func(call goja.FunctionCall) goja.Value {
		check()
		text, ok := call.Argument(0).Export().(string)
		if !ok || strings.TrimSpace(text) == "" {
			panic(vm.NewTypeError("remindの本文を文字列で指定してください"))
		}
		if r.deliver == nil {
			panic(vm.NewGoError(fmt.Errorf("通知の送信経路がありません")))
		}
		reminderContext, _ := json.Marshal(map[string]string{"schedule_id": id, "run_id": runID})
		prompt := types.ConversationRecord{ID: uuid.NewString(), Role: types.RoleSystem, Source: RemindSource, Title: name, Text: "[アプリのスケジュール: " + name + "]\n実行時刻になりました。次の指示を今すぐ実行してください。指示に時刻や「〜後に」などの表現が含まれていても、それは登録時の表現なので、新しいスケジュールの登録や内容の復唱はしないでください。\n指示: " + text}
		if err := r.deliver(ctx, types.ExternalInput(prompt, reminderContext)); err != nil {
			if deliveryErr == nil {
				deliveryErr = err
			}
			panic(vm.NewGoError(err))
		}
		return goja.Undefined()
	})
	_, err = vm.RunProgram(program)
	if deliveryErr != nil {
		return fmt.Errorf("履歴または通知の受付: %w", deliveryErr)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("スクリプトの実行期限: %w", ctx.Err())
	}
	if err != nil {
		return fmt.Errorf("スクリプトの実行: %w", err)
	}
	return nil
}
