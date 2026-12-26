// Package progressspeech は、作業途中の短い返答をユーザーへ伝えるツール。
package progressspeech

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
)

const Name = "speak_progress"
const maxChars = 80

type Tool struct{}

func (Tool) Name() string { return Name }

func (Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	text, ok := args["text"].(string)
	if !ok || strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > maxChars || len(args) != 1 {
		return nil, fmt.Errorf("textに%d文字以内の短い途中の返答だけを指定してください", maxChars)
	}
	if err := execution.DeliverInterimReply(ctx, strings.TrimSpace(text)); err != nil {
		return nil, err
	}
	return map[string]any{"accepted": true}, nil
}

func (Tool) Definition() map[string]any {
	return map[string]any{
		"type": "function", "name": Name, "strict": true,
		"tags":        []string{"会話"},
		"description": "ユーザーへの作業が長引きそうと判断したときだけ、途中で短く一言伝える。1依頼につき最大1回。返事を待たず同じ作業を続け、最後は通常の返答を返す。",
		"parameters": map[string]any{
			"type":       "object",
			"properties": map[string]any{"text": map[string]any{"type": "string", "description": "作業途中の自然な一言。最大80文字。"}},
			"required":   []string{"text"}, "additionalProperties": false,
		},
	}
}

var _ tools.Handler = Tool{}
var _ tools.DefinitionProvider = Tool{}
