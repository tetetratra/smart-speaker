// Package historyimage は、保存済みの添付画像1枚を今回の頭脳AIの応答へ戻す。
package historyimage

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/google/uuid"
)

const Name = "read_conversation_image"

type deliveryKey struct{}

// WithDelivery は、このツールの実行結果と画像本体を別に受け取る。永続化されるツール結果には画像を入れない。
func WithDelivery(ctx context.Context, deliver func(string)) context.Context {
	return context.WithValue(ctx, deliveryKey{}, deliver)
}

type Tool struct {
	Read func(id string) ([]byte, string, error)
}

func (Tool) Name() string { return Name }

func (t Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	id, ok := args["image_id"].(string)
	parsed, err := uuid.Parse(id)
	if !ok || len(args) != 1 || err != nil || parsed.String() != id {
		return nil, fmt.Errorf("履歴の添付画像IDを1個だけ指定してください")
	}
	deliver, ok := ctx.Value(deliveryKey{}).(func(string))
	if !ok {
		return nil, fmt.Errorf("添付画像は頭脳AIの応答中だけ読み直せます")
	}
	data, mediaType, err := t.Read(id)
	if err != nil {
		return nil, fmt.Errorf("その添付画像は履歴から読み出せません")
	}
	deliver("data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data))
	return map[string]any{"image_id": id, "loaded": true}, nil
}

func (Tool) Definition() map[string]any {
	return map[string]any{
		"type": "function", "name": Name, "strict": true,
		"description": "履歴の添付画像IDで保存済みの画像を1枚読む。ユーザーが以前の画像を指定したときや、今回の回答に画像の中身が必要で、履歴に参照しかないときだけ使う。画像を探すための一覧や検索ではない。画像を確認できないときは中身を推測しない。",
		"parameters": map[string]any{
			"type":       "object",
			"properties": map[string]any{"image_id": map[string]any{"type": "string", "description": "参照に表示されている添付画像ID"}},
			"required":   []string{"image_id"}, "additionalProperties": false,
		},
	}
}
