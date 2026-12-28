// Package script はスケジュールの開始・失敗を記録し、共通のアクション実行器を呼ぶ。
package script

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	resolve func(string) (actions.Action, error)
	timeout time.Duration
}

func New(execute func(context.Context, types.ToolRequest) types.ToolResultRecord, deliver func(context.Context, types.ConversationInput) error) *Runner {
	return &Runner{execute: execute, deliver: deliver, timeout: MaxDuration}
}
func (r *Runner) WithTitle(title func(string, json.RawMessage) string) *Runner {
	r.title = title
	return r
}
func (r *Runner) WithActions(resolve func(string) (actions.Action, error)) *Runner {
	r.resolve = resolve
	return r
}
func (r *Runner) Run(parent context.Context, id, actionID string, event json.RawMessage, testing bool) (runErr error) {
	name := actionID
	var action actions.Action
	var lookupErr error
	if r.resolve == nil {
		lookupErr = fmt.Errorf("アクション一覧を利用できません")
	} else {
		action, lookupErr = r.resolve(actionID)
		if lookupErr == nil {
			name = action.DisplayDescription()
		}
	}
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
			deliveryErr = execution.Record(child, req, result, title, true, r.deliver)
		}
		return deliveryErr
	}
	ctx = execution.WithObserver(ctx, observer)
	if lookupErr != nil {
		return lookupErr
	}
	var payload map[string]any
	if err := json.Unmarshal(event, &payload); err != nil || payload == nil {
		return fmt.Errorf("スケジュールのeventはJSONオブジェクトが必要です")
	}
	out := actions.Invoke(ctx, action.Name, map[string]any{"event": payload}, r.execute)
	if message, ok := out["error"].(string); ok && message != "" {
		failures = append(failures, errors.New(message))
	}
	if deliveryErr != nil {
		failures = append(failures, deliveryErr)
	}
	return errors.Join(failures...)
}
