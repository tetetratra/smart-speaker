// Package reminders は頭脳AIに登録済みの指示への対応を依頼する。
package reminders

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
	"strings"
)

type Tool struct {
	Deliver func(context.Context, types.ConversationInput) error
}

func (t *Tool) Name() string { return "remind" }
func (t *Tool) Definition() map[string]any {
	return map[string]any{"type": "function", "tags": []string{"会話", "システム"}, "name": t.Name(), "description": "頭脳AIに、登録済みの指示を今すぐ実行するよう依頼します。日時を予約する機能ではありません。戻り値は受付結果で、頭脳AIの処理完了は待ちません。", "parameters": map[string]any{"type": "object", "properties": map[string]any{"text": map[string]any{"type": "string", "description": "今すぐ実行してほしい指示"}, "tier": map[string]any{"type": []string{"string", "null"}, "enum": []any{"low", "medium", "high", nil}, "description": "頭脳AIの難易度。省略またはnullなら既定のモデル"}}, "required": []string{"text"}, "additionalProperties": false}}
}
func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	for key := range args {
		if key != "text" && key != "tier" {
			return nil, fmt.Errorf("未対応の引数: %s", key)
		}
	}
	text, _ := args["text"].(string)
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("textに指示を指定してください")
	}
	var tier types.BrainTier
	if value := args["tier"]; value != nil {
		raw, ok := value.(string)
		tier = types.BrainTier(raw)
		if !ok || (tier != types.BrainTierLow && tier != types.BrainTierMedium && tier != types.BrainTierHigh) {
			return nil, fmt.Errorf("tierはlow、medium、high、またはnullで指定してください")
		}
	}
	meta := map[string]any{}
	_ = json.Unmarshal(execution.DeliveryContext(ctx), &meta)
	title := "リマインダー"
	if name, _ := meta["schedule_name"].(string); name != "" {
		title += "：" + name
	}
	// 実行結果の発話抑制は通知に引き継がない。スケジュール以外からも同じ指示を実行できる。
	delete(meta, "delivery")
	raw, _ := json.Marshal(meta)
	record := types.ConversationInput{ID: uuid.NewString(), Role: types.RoleSystem, Source: t.Name(), Title: title, Record: types.ConversationRecord{Text: "登録済みの次の指示を今すぐ実行してください。指示に時刻や「〜後に」などの表現があっても、新しいスケジュールの登録や内容の復唱はしないでください。\n指示: " + text}}
	delivery := types.ExternalInput(record, raw)
	delivery.RetainTitleOnly = true
	if err := execution.DeliverInput(types.WithDeliveryBrainTier(types.WithDeliveryReplyTo(ctx, raw), tier), t.Deliver, delivery); err != nil {
		return nil, err
	}
	return map[string]any{"accepted": true}, nil
}
