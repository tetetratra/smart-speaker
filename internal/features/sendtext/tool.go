// Package sendtext は、音読する本文を会話の応答へ渡すツールを持つ。
package sendtext

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
)

const Name = "send_text"
const maxChars = 6000

type deliveryKey struct{}

// WithDelivery は、会話の応答として送る本文の渡し先を指定する。
func WithDelivery(ctx context.Context, deliver func(string, bool)) context.Context {
	return context.WithValue(ctx, deliveryKey{}, deliver)
}

type Tool struct{}

func (Tool) Name() string { return Name }

func (Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	text, ok := args["text"].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("textに音読する本文だけを指定してください")
	}
	if utf8.RuneCountInString(text) > maxChars {
		return nil, fmt.Errorf("textは%d文字までです。音読する範囲を区切ってください", maxChars)
	}
	followUp := false
	if v, exists := args[types.FollowUpOnSilenceKey]; exists {
		followUp, ok = v.(bool)
		if !ok {
			return nil, fmt.Errorf("follow_up_on_silenceは真偽値で指定してください")
		}
	}
	for k := range args {
		if k != "text" && k != types.FollowUpOnSilenceKey {
			return nil, fmt.Errorf("未対応の引数: %s", k)
		}
	}
	deliver, ok := ctx.Value(deliveryKey{}).(func(string, bool))
	if !ok {
		return nil, fmt.Errorf("send_textの本文を返す先がありません")
	}
	deliver(text, followUp)
	return map[string]any{"accepted": true}, nil
}

func (Tool) Definition() map[string]any {
	return map[string]any{
		"type": "function", "name": Name, "strict": true,
		"description": "ユーザーから音読を頼まれたら、確認した指定範囲の本文をそのままこのツールで送ってください。ユーザーへの伝え方はこのツールに任せてください。",
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				types.FollowUpOnSilenceKey: map[string]any{"type": "boolean", "description": "返事がなくても、頼まれた範囲の続きを読む必要がある場合だけtrue。"},
				"text":                     map[string]any{"type": "string", "description": fmt.Sprintf("音読する原文だけを指定します。最大%d文字。前置き、要約、操作指示は含めないでください。", maxChars)},
			},
			"required": []string{"text", types.FollowUpOnSilenceKey}, "additionalProperties": false,
		},
	}
}

var _ tools.Handler = Tool{}
var _ tools.DefinitionProvider = Tool{}
