// Package sendtext は、音読する本文を会話の応答へ渡すツールを持つ。
package sendtext

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/tetetratra/smart-speaker/internal/tools"
)

const Name = "send_text"
const maxChars = 6000

type deliveryKey struct{}

// WithDelivery は、音読を受け付ける会話から呼び出すときだけ、本文の渡し先を指定する。
func WithDelivery(ctx context.Context, deliver func(string)) context.Context {
	return context.WithValue(ctx, deliveryKey{}, deliver)
}

type Tool struct{}

func (Tool) Name() string { return Name }

func (Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	text, ok := args["text"].(string)
	if len(args) != 1 || !ok || strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("textに音読する本文だけを指定してください")
	}
	if utf8.RuneCountInString(text) > maxChars {
		return nil, fmt.Errorf("textは%d文字までです。音読する範囲を区切ってください", maxChars)
	}
	deliver, ok := ctx.Value(deliveryKey{}).(func(string))
	if !ok {
		return nil, fmt.Errorf("send_textはユーザーとの音声会話または画面からの文字入力でのみ実行できます")
	}
	deliver(text)
	return map[string]any{"accepted": true}, nil
}

func (Tool) Definition() map[string]any {
	return map[string]any{
		"type": "function", "name": Name, "strict": true,
		"description": "ユーザーから明示的に音読を頼まれ、通常の返答では音声を出せないときに、確認済みの本文を既存の音声合成へ渡します。本文が確認できない、アクセスできない、または読み上げられない理由が音声の出力手段以外にあるときは使わないでください。再生の完了は待ちません。音読する範囲の本文がそろった時点で、このツールだけを呼び出してください。",
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"text": map[string]any{"type": "string", "description": fmt.Sprintf("音読する原文だけを指定します。最大%d文字。前置き、要約、操作指示は含めないでください。", maxChars)},
			},
			"required": []string{"text"}, "additionalProperties": false,
		},
	}
}

var _ tools.Handler = Tool{}
var _ tools.DefinitionProvider = Tool{}
