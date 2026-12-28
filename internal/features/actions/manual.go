package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/tools/javascript"
	"github.com/tetetratra/smart-speaker/internal/types"
)

var ErrManualExecution = errors.New("アクションの実行に失敗しました")

// ExecuteManual は画面から指定されたアクションをスケジュールと同じ実行器・履歴経路で実行する。
// AIへの公開可否は手動実行の権限ではない。
func (r *Runtime) ExecuteManual(parent context.Context, id string, args map[string]any) (map[string]any, error) {
	action, err := ResolveAction(r.List(), id)
	if err != nil {
		return nil, err
	}
	resolved, err := schema(action.Parameters)
	if err != nil {
		return nil, fmt.Errorf("引数定義: %w", err)
	}
	if args == nil {
		return nil, fmt.Errorf("引数をJSONオブジェクトで指定してください")
	}
	if err := resolved.Validate(args); err != nil {
		return nil, fmt.Errorf("引数: %w", err)
	}
	if r.Execute == nil || r.Deliver == nil {
		return nil, fmt.Errorf("%w: 実行・記録経路がありません", ErrManualExecution)
	}
	ctx, cancel := context.WithTimeout(parent, javascript.MaxDuration)
	defer cancel()
	ctx = execution.WithUserInitiated(ctx)
	ctx = execution.WithInputDelivery(ctx, r.Deliver)
	var deliveryErr error
	ctx = execution.WithObserver(ctx, func(child context.Context, req types.ToolRequest, result types.ToolResultRecord) error {
		title := req.Name
		if r.Title != nil {
			title = r.Title(req.Name, req.Arguments)
		}
		if deliveryErr == nil {
			// Executor が observer に渡す context には呼び出し元のリクエストが入る。
			// 手動実行の直下だけ表示し、子アクションは記録のみとする。
			deliveryErr = execution.Record(child, req, result, title, execution.Request(child).Name != "", r.Deliver)
		}
		return deliveryErr
	})
	out := Invoke(ctx, action.Name, args, r.Execute)
	if deliveryErr != nil {
		return nil, fmt.Errorf("%w: %v", ErrManualExecution, deliveryErr)
	}
	raw, _ := json.Marshal(out)
	if message := types.OutputError(string(raw)); message != "" {
		return nil, fmt.Errorf("%w: %s", ErrManualExecution, message)
	}
	screenoperation.New(r.Deliver).Record(parent, "アクション実行", fmt.Sprintf("アクション「%s」（%s）を実行した。", action.DisplayDescription(), action.Name))
	return out, nil
}
