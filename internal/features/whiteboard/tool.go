// Package whiteboard は、画面のホワイトボードに文章を書く会話中のツールを持つ。
package whiteboard

import (
	"context"
	"fmt"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/tools"
)

const toolName = "set_whiteboard"

const (
	toolDescription = `アプリ画面のホワイトボード表示へ情報を追記します。
予定・注意事項・要点など、口頭だけでは伝わりにくい情報を画面に残したいときに使ってください。
「ここをもっと詳しく書いて」などの追加表示にも使えます。既存の取得結果で足りる場合は、その情報を使って説明を追加してください。
情報取得ツールの結果も、画面に残す必要があれば口頭説明より先にこのツールで要点を残してください。
返答や感想ではなく、表示用の簡潔な内容だけを書いてください。
`
	contentDescription = `ホワイトボードに追記する文章。7行程度を目安にし、URLやリンク付きテキストは含めないでください。`
)

type Tool struct{}

func New() *Tool {
	return &Tool{}
}

func (t *Tool) Name() string { return toolName }

func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	content := strings.TrimSpace(asString(args["content"]))
	content = strings.ReplaceAll(content, `\n`, "\n")
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("content is required")
	}
	return map[string]any{
		"content":      content,
		"updated":      true,
		"instructions": resultInstructions,
	}, nil
}

func (t *Tool) Definition() map[string]any {
	return map[string]any{
		"type":        "function",
		"name":        toolName,
		"description": toolDescription,
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"content": map[string]any{
					"type":        "string",
					"description": contentDescription,
				},
			},
			"required":             []string{"content"},
			"additionalProperties": false,
		},
	}
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

var _ tools.Handler = (*Tool)(nil)
var _ tools.DefinitionProvider = (*Tool)(nil)

// resultInstructions は更新結果を受けたAIへの指示。
//
// ホワイトボードに答えの中身をすべて書くと、AIが「もう伝えた」と判断して何も話さないことがあった。
// そこで最初に、書いただけでは答えが伝わっていないことを伝える。
const resultInstructions = "ホワイトボード更新の結果です。ホワイトボードに書いただけでは、答えはユーザーに伝わっていません。「話すか黙るかの決め方」で黙る場合を除き、続けて「## 要点」を書いてください。「書いた」とだけ伝えるのは不要で、同じ内容の再更新もしないでください。失敗時はその旨を短く伝え、同じ更新を自動で繰り返さないでください。"
