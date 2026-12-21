// Package historyimage は、保存済みの添付画像1枚を会話に添付し直す。
package historyimage

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

const Name = "read_conversation_image"

type Tool struct {
	History *conversationhistory.Store
	Deliver execution.InputDelivery
}

func (Tool) Name() string { return Name }

func (t Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	id, ok := args["image_id"].(string)
	parsed, err := uuid.Parse(id)
	if !ok || len(args) != 1 || err != nil || parsed.String() != id {
		return nil, fmt.Errorf("履歴の添付画像IDを1個だけ指定してください")
	}
	input := types.ExternalInput(types.ConversationRecord{
		Role: types.RoleBackground, Source: Name, Title: "過去の添付画像",
		Text: "履歴の添付画像 " + id + " を読み直しました。添付を見て元の依頼に答えてください。同じ画像を取り直す必要はありません。",
	}, execution.DeliveryContext(ctx))
	if !input.ModelShouldRespond {
		return nil, fmt.Errorf("履歴への追加だけを行う呼び出しでは、画像を添付して応答を依頼できません")
	}
	data, mediaType, err := t.History.RecordedImage(id)
	if err != nil {
		return nil, fmt.Errorf("その添付画像は履歴から読み出せません")
	}
	// 通常の添付と同じく新しい記録には新しいIDを使う。退避済みの元IDを画面に再公開しない。
	input.Record.Images, err = t.History.SaveImages([]types.PreparedConversationImage{{Data: data, MediaType: mediaType}})
	if err != nil {
		return nil, err
	}
	if err := execution.DeliverInput(ctx, t.Deliver, input); err != nil {
		return nil, errors.Join(err, t.History.DiscardImages(input.Record.Images))
	}
	return map[string]any{"accepted": true}, nil
}

func (Tool) Definition() map[string]any {
	return map[string]any{
		"type": "function", "name": Name, "strict": true,
		"description": "保存済みの画像を履歴の添付画像IDで1枚だけ会話に添付し直し、別の応答を依頼する。ユーザーが以前の画像を指定したときや、今回の回答に画像の中身が必要で、履歴に参照しかないときだけ使う。画像を探すための一覧や検索ではない。成功の戻り値は受付だけで、画像や回答ではない。呼び出した側は先に答えず、no_reply=trueで終える。添付を受け取った側は同じツールを再度呼ばず、画像を見て元の依頼に答える。失敗したら中身を推測しない。",
		"parameters": map[string]any{
			"type":       "object",
			"properties": map[string]any{"image_id": map[string]any{"type": "string", "description": "参照に表示されている添付画像ID"}},
			"required":   []string{"image_id"}, "additionalProperties": false,
		},
	}
}
