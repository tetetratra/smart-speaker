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
	record := types.ConversationInput{ID: uuid.NewString(), Role: types.RoleTool, Source: req.Name, Title: title,
		Error: types.OutputError(string(raw)), Record: types.ConversationRecord{Text: req.Name + ": " + string(req.Arguments) + " → " + string(raw)}}
	input := types.ExternalInput(record, DeliveryContext(ctx))
	input.RetainTitleOnly = true
	return deliver(types.WithDeliveryReplyTo(ctx, DeliveryContext(ctx)), input)
}
