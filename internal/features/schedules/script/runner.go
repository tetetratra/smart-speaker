// Package script はスケジュールの開始・失敗を記録し、共通のJavaScript実行器を呼ぶ。
package script

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/dop251/goja"
	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/tools/javascript"
	"github.com/tetetratra/smart-speaker/internal/types"
	"time"
)

const Source = "schedule"
const MaxDuration = javascript.MaxDuration

type Runner struct {
	execute func(context.Context, types.ToolRequest) types.ToolResultRecord
	title   func(string, json.RawMessage) string
	deliver func(context.Context, types.ConversationInput) error
	names   func() []string
	timeout time.Duration
}

func New(execute func(context.Context, types.ToolRequest) types.ToolResultRecord, deliver func(context.Context, types.ConversationInput) error) *Runner {
	return &Runner{execute: execute, deliver: deliver, timeout: MaxDuration, names: func() []string { return nil }}
}
func (r *Runner) WithTitle(title func(string, json.RawMessage) string) *Runner {
	r.title = title
	return r
}
func (r *Runner) WithNames(names func() []string) *Runner { r.names = names; return r }
func Compile(source string) (*goja.Program, error)        { return javascript.Compile(source) }
func (r *Runner) Run(ctx context.Context, id, name, source string) error {
	return r.RunWithEvent(ctx, id, name, source, nil)
}
func (r *Runner) RunWithEvent(ctx context.Context, id, name, source string, event json.RawMessage) error {
	return r.run(ctx, id, name, source, event, false)
}
func (r *Runner) TestWithEvent(ctx context.Context, id, name, source string, event json.RawMessage) error {
	return r.run(ctx, id, name, source, event, true)
}
func (r *Runner) run(parent context.Context, id, name, source string, event json.RawMessage, testing bool) (runErr error) {
	runID := uuid.NewString()
	metadata, _ := json.Marshal(map[string]string{"delivery": "history_only", "schedule_id": id, "schedule_name": name, "run_id": runID})
	publish := func(ctx context.Context, record types.ConversationInput) error {
		if r.deliver == nil {
			return fmt.Errorf("履歴の送信経路がありません")
		}
		record.ID = runID + "/" + record.ID
		record.Source = Source
		input := types.ExternalInput(record, metadata)
		input.RetainTitleOnly = true
		return r.deliver(ctx, input)
	}
	if err := publish(parent, types.ConversationInput{ID: "start", Role: types.RoleSystem, Title: "スケジュール開始：" + name, Record: types.ConversationRecord{Text: "[スケジュール開始: " + name + "]"}}); err != nil {
		return err
	}
	defer func() {
		if runErr != nil {
			_ = publish(parent, types.ConversationInput{ID: "end", Role: types.RoleSystem, Title: "スケジュール失敗：" + name, Record: types.ConversationRecord{Text: "[スケジュール失敗: " + name + "] " + runErr.Error()}, Error: runErr.Error()})
		}
	}()
	ctx, cancel := context.WithTimeout(parent, r.timeout)
	defer cancel()
	ctx = execution.WithDeliveryContext(ctx, metadata)
	ctx = execution.WithInputDelivery(ctx, r.deliver)
	var failures []error
	var deliveryErr error
	observer := func(child context.Context, req types.ToolRequest, result types.ToolResultRecord) error {
		if testing {
			if message := types.OutputError(string(result.Output)); message != "" {
				failures = append(failures, fmt.Errorf("%s: %s", req.Name, message))
			}
		}
		title := req.Name
		if r.title != nil {
			title = r.title(req.Name, req.Arguments)
		}
		if deliveryErr == nil {
			deliveryErr = execution.Record(child, req, result, title, r.deliver)
		}
		return deliveryErr
	}
	ctx = execution.WithObserver(ctx, observer)
	_, err := javascript.Run(ctx, source, false, nil, event, r.names(), func(child context.Context, name string, args map[string]any) (map[string]any, error) {
		if deliveryErr != nil {
			return nil, deliveryErr
		}
		out := actions.Invoke(child, name, args, r.execute)
		return out, deliveryErr
	})
	if err != nil {
		failures = append(failures, err)
	}
	if deliveryErr != nil {
		failures = append(failures, deliveryErr)
	}
	return errors.Join(failures...)
}
