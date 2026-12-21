package execution

import (
	"context"
	"encoding/json"
	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type observerKey struct{}
type requestKey struct{}
type Observer func(context.Context, types.ToolRequest, types.ToolResultRecord) error

func WithObserver(ctx context.Context, observer Observer) context.Context {
	return context.WithValue(ctx, observerKey{}, observer)
}
func HasObserver(ctx context.Context) bool { return ctx.Value(observerKey{}) != nil }
func Request(ctx context.Context) types.ToolRequest {
	req, _ := ctx.Value(requestKey{}).(types.ToolRequest)
	return req
}

// Record は子アクションの結果も通常のツール結果として画面と履歴へ送る。
func Record(ctx context.Context, req types.ToolRequest, result types.ToolResultRecord, title string, deliver func(context.Context, types.ConversationInput) error) error {
	var output map[string]any
	_ = json.Unmarshal(result.Output, &output)
	delete(output, "instructions")
	raw, _ := json.Marshal(output)
	record := types.ConversationRecord{ID: uuid.NewString(), Role: types.RoleTool, RetainTitleOnly: true, Source: req.Name, Title: title,
		// 子の結果が先に届いても、画面ではアクションを呼び出した順に並べる。
		StartedAt: result.StartedAt, OmitFromPastHistory: result.OmitFromPastHistory,
		CallID: req.ToolCallID, GenerationID: req.GenerationID, Arguments: string(req.Arguments), Output: string(raw),
		Text: req.Name + ": " + string(req.Arguments) + " → " + string(raw), Error: types.OutputError(string(raw))}
	return deliver(ctx, types.ExternalInput(record, DeliveryContext(ctx)))
}
