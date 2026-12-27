// Package whiteboard はホワイトボードとウィジェットのブロック形式・保存・配信を扱う。
package whiteboard

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
)

const blockKitExample = `{"blocks":[{"type":"markdown","text":"## 今日の予定"},{"type":"table","rows":[[{"type":"raw_text","text":"時刻"}],[{"type":"raw_text","text":"10:00"}]]},{"type":"image","image_url":"https://example.com/photo.png","alt_text":"会場の写真"}]}`

type Tool struct{ Store *Store }

func (t *Tool) Name() string { return "set_" + t.Store.target.stateType }

type cell struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type block struct {
	Type     string   `json:"type"`
	Text     *string  `json:"text,omitempty"`
	HTML     *string  `json:"html,omitempty"`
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
		return nil, fmt.Errorf("%sを保存できません: %w", t.Store.target.label, err)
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
			case "html":
				valid = b.HTML != nil && strings.TrimSpace(*b.HTML) != ""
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
				valid = strings.TrimSpace(b.AltText) != "" && (conversationImagePath(b.ImageURL) ||
					(err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil))
			}
			if !valid {
				return nil, fmt.Errorf("blocks[%d]: markdown、table（raw_textセル）、image（HTTPS URLまたは保存済み画像の表示用URLと代替テキスト）、またはhtml（HTML断片）を指定してください", i)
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

// 保存済み画像には配信先ホストを埋め込まず、既存APIの正規のUUIDパスだけを許す。
func conversationImagePath(path string) bool {
	id, ok := strings.CutPrefix(path, types.ConversationImagePathPrefix)
	parsed, err := uuid.Parse(id)
	return ok && err == nil && parsed.String() == id
}

func (t *Tool) Definition() map[string]any {
	str := map[string]any{"type": "string"}
	object := func(properties map[string]any, required ...string) map[string]any {
		return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
	}
	array := func(items any) map[string]any { return map[string]any{"type": "array", "items": items} }
	kind := func(name string) map[string]any { return map[string]any{"type": "string", "enum": []string{name}} }
	return map[string]any{
		"type": "function", "name": t.Name(),
		"tags":        []string{t.Store.target.label},
		"description": t.Store.target.guidance + t.Store.target.label + "全体を blocks で置き換えます。もう一方の表示内容には影響しません。通常は Slack Block Kit の markdown（text）、table（rows は行の配列、各セルは type=raw_text と text）、image（HTTPS または保存済み画像の表示用URLを image_url に、説明を alt_text に指定）を使います。自由な図・グラフ・カード等には html（html に HTML断片を指定）も使用できます。HTML、インラインCSS、SVG、MathMLで描画し、JavaScript・外部リソース・フォーム送信・リンク遷移は使えません。添付画像や画面取得の結果に示された画像IDは /api/conversation/images/{id} という表示用URLで参照できます。保存済み画像は image ブロック、または HTML の img の src にこの相対URLを指定して表示してください。画像データの埋め込みや表示のためだけの画像再取得は不要です。数式は markdown、table、html のテキスト内で $...$（インライン）または $$...$$（別行）で記述すると MathJax で描画します。HTMLブロックはそれぞれ表示枠内の隔離された領域でスクロールできます。例: {\"blocks\":[{\"type\":\"html\",\"html\":\"<h2>今日の予定</h2><p style=\\\"color:teal\\\">10:00 打ち合わせ</p>\"}]}。文章だけでも markdown を使い、表の1行目には見出しを置きます。画像は表示したい画像の実在するURLがある場合だけ使います。残したい内容もまとめて渡し、空の配列で消去します。JSON例: " + blockKitExample,
		"parameters": object(map[string]any{"blocks": array(map[string]any{"anyOf": []any{
			object(map[string]any{"type": kind("markdown"), "text": str}, "type", "text"),
			object(map[string]any{"type": kind("table"), "rows": array(array(object(map[string]any{"type": kind("raw_text"), "text": str}, "type", "text")))}, "type", "rows"),
			object(map[string]any{"type": kind("image"), "image_url": str, "alt_text": str}, "type", "image_url", "alt_text"),
			object(map[string]any{"type": kind("html"), "html": str}, "type", "html"),
		}})}, "blocks"),
	}
}

var _ tools.Handler = (*Tool)(nil)
var _ tools.DefinitionProvider = (*Tool)(nil)
