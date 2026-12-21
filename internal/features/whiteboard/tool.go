// Package whiteboard は画面に表示する最新のホワイトボードを扱う。
package whiteboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/tools"
)

const toolName = "set_whiteboard"

const blockKitExample = `{"blocks":[{"type":"markdown","text":"## 今日の予定"},{"type":"table","rows":[[{"type":"raw_text","text":"時刻"}],[{"type":"raw_text","text":"10:00"}]]},{"type":"image","image_url":"https://example.com/photo.png","alt_text":"会場の写真"}]}`

type Tool struct{ Store *Store }

func (t *Tool) Name() string { return toolName }

type cell struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type block struct {
	Type     string   `json:"type"`
	Text     *string  `json:"text,omitempty"`
	Rows     [][]cell `json:"rows,omitempty"`
	ImageURL string   `json:"image_url,omitempty"`
	AltText  string   `json:"alt_text,omitempty"`
}

func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	blocks, err := boardBlocks(args)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := t.Store.Replace(blocks); err != nil {
		return nil, fmt.Errorf("ホワイトボードを保存できません: %w", err)
	}
	return map[string]any{}, nil
}

func boardBlocks(args map[string]any) ([]block, error) {
	switch {
	case len(args) != 1:
		return nil, fmt.Errorf("blocks を指定してください（既存のスクリプトでは content も使用できます）")
	case args["blocks"] != nil:
		raw, err := json.Marshal(args["blocks"])
		if err != nil {
			return nil, err
		}
		var blocks []block
		if err := json.Unmarshal(raw, &blocks); err != nil || blocks == nil {
			return nil, fmt.Errorf("blocks は Block Kit の配列で指定してください")
		}
		for i, b := range blocks {
			valid := false
			switch b.Type {
			case "markdown":
				valid = b.Text != nil
			case "table":
				valid = len(b.Rows) > 0
				for _, row := range b.Rows {
					if len(row) == 0 {
						valid = false
					}
					for _, c := range row {
						if c.Type != "raw_text" {
							valid = false
						}
					}
				}
			case "image":
				u, err := url.Parse(b.ImageURL)
				valid = err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && strings.TrimSpace(b.AltText) != ""
			}
			if !valid {
				return nil, fmt.Errorf("blocks[%d]: markdown、table（raw_textセル）、またはimage（HTTPS URLと代替テキスト）を指定してください", i)
			}
		}
		return blocks, nil
	default:
		// 配置済みのスケジュールやアクションが渡す content も、同じ Markdown ブロックになる。
		content, _ := args["content"].(string)
		text := strings.TrimSpace(strings.ReplaceAll(content, `\n`, "\n"))
		if text == "" {
			return nil, fmt.Errorf("content is required")
		}
		return []block{{Type: "markdown", Text: &text}}, nil
	}
}

func (t *Tool) Definition() map[string]any {
	str := map[string]any{"type": "string"}
	object := func(properties map[string]any, required ...string) map[string]any {
		return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
	}
	array := func(items any) map[string]any { return map[string]any{"type": "array", "items": items} }
	kind := func(name string) map[string]any { return map[string]any{"type": "string", "enum": []string{name}} }
	return map[string]any{
		"type": "function", "name": toolName,
		"description": "ホワイトボード全体を Slack Block Kit の blocks で置き換えます。対応するのは markdown（text）、table（rows は行の配列、各セルは type=raw_text と text）、image（HTTPS の image_url と alt_text）の3種類だけです。文章だけでも markdown を使い、表の1行目には見出しを置きます。画像は表示したい画像の実在するURLがある場合だけ使います。残したい内容もまとめて渡し、空の配列で消去します。JSON例: " + blockKitExample,
		"parameters": object(map[string]any{"blocks": array(map[string]any{"anyOf": []any{
			object(map[string]any{"type": kind("markdown"), "text": str}, "type", "text"),
			object(map[string]any{"type": kind("table"), "rows": array(array(object(map[string]any{"type": kind("raw_text"), "text": str}, "type", "text")))}, "type", "rows"),
			object(map[string]any{"type": kind("image"), "image_url": str, "alt_text": str}, "type", "image_url", "alt_text"),
		}})}, "blocks"),
	}
}

var _ tools.Handler = (*Tool)(nil)
var _ tools.DefinitionProvider = (*Tool)(nil)
