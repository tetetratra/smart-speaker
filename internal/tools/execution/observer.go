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

// Record はツール結果を保存する。表示の要否は呼び出し元が指定する。
func Record(ctx context.Context, req types.ToolRequest, result types.ToolResultRecord, title string, userAlreadyKnows bool, deliver func(context.Context, types.ConversationInput) error) error {
	var output map[string]any
	_ = json.Unmarshal(result.Output, &output)
	delete(output, "instructions")
	raw, _ := json.Marshal(output)
	record := types.ConversationInput{ID: uuid.NewString(), Role: types.RoleTool, Source: req.Name, Title: title,
		Error: types.OutputError(string(raw)), Record: types.ConversationRecord{Text: req.Name + ": " + string(req.Arguments) + " → " + string(raw)}}
	input := types.ExternalInput(record, DeliveryContext(ctx))
	input.RetainTitleOnly = true
	input.UserAlreadyKnows = userAlreadyKnows
	return deliver(types.WithDeliveryReplyTo(ctx, DeliveryContext(ctx)), input)
}
