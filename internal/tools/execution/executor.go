package execution

import (
	"context"
	"encoding/json"
	"time"

	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// Executor は会話とスケジュールで共有する、1回分のツール実行処理。
type Executor struct {
	// handlers は、いま使えるツールを返す。MCP の認可の直後などにツールが増えるので、呼ぶたびに取り直す。
	handlers func() map[string]tools.Handler
}

// New は、決まったツールで実行器を作る。
func New(handlers map[string]tools.Handler) *Executor {
	return NewDynamic(func() map[string]tools.Handler { return handlers })
}

// NewDynamic は、実行のたびに handlers からツールを取り直す実行器を作る。
func NewDynamic(handlers func() map[string]tools.Handler) *Executor {
	return &Executor{handlers: handlers}
}

func (e *Executor) handler(name string) (tools.Handler, bool) {
	h, ok := e.handlers()[name]
	return h, ok
}

// Title は、画面に出すツールのタイトルを引数から作る。件名がない場合や引数が壊れている場合も、ツール名は残す。
func (e *Executor) Title(name string, arguments json.RawMessage) string {
	h, _ := e.handler(name)
	provider, ok := h.(tools.TitleProvider)
	if !ok {
		return name
	}
	args := map[string]any{}
	if err := json.Unmarshal(arguments, &args); err != nil || args == nil {
		return name
	}
	if subject := provider.Title(args); subject != "" {
		return name + ": " + subject
	}
	return name
}

// Execute は成功と失敗を同じJSON形式で返す。
func (e *Executor) Execute(ctx context.Context, req types.ToolRequest) types.ToolResultRecord {
	startedAt := time.Now()
	args := map[string]any{}
	var argsErr error
	if len(req.Arguments) > 0 {
		argsErr = json.Unmarshal(req.Arguments, &args)
	}
	handler, registered := e.handler(req.Name)
	var result map[string]any
	if err := ctx.Err(); err != nil {
		result = map[string]any{"error": err.Error()}
	} else if argsErr != nil || args == nil {
		result = map[string]any{"error": "invalid tool arguments"}
	} else if !registered {
		result = map[string]any{"error": "unknown function: " + req.Name}
	} else {
		out, err := handler.Run(context.WithValue(ctx, requestKey{}, req), args)
		if err != nil {
			result = map[string]any{"error": err.Error()}
		} else {
			result = out
		}
	}
	var images []string
	if image, ok := result[tools.ImageResultKey].(tools.ImageResult); ok {
		if err := image.Validate(); err != nil {
			result = map[string]any{"error": err.Error()}
		} else {
			images = []string{image.URL}
			result[tools.ImageResultKey] = "画像を添付しました"
		}
	}
	output, err := json.Marshal(result)
	if err != nil {
		output = []byte(`{"error":"result encoding failed"}`)
	}
	record := types.ToolResultRecord{ToolCallID: req.ToolCallID, Name: req.Name, GenerationID: req.GenerationID, Output: output, ImageURLs: images, StartedAt: startedAt}
	if observer, ok := ctx.Value(observerKey{}).(Observer); ok {
		if err := observer(ctx, req, record); err != nil {
			record.Output, _ = json.Marshal(map[string]any{"error": err.Error()})
			record.ImageURLs = nil
		}
	}
	return record
}
