// Package events は、ツールや外部HTTPから会話へのイベントを発行する。
package events

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
)

const Source = "custom_event"

const SourceDescription = "publish_eventで発行したイベント。title・text・metadataで内容を絞り込めます。"

type Tool struct {
	Deliver func(context.Context, types.ConversationInput) error
}

// Input はこのツールで発行するイベントの内容と、AIへの対応依頼を持つ。
type Input struct {
	Title              string `json:"title"`
	Text               string `json:"text"`
	Metadata           string `json:"metadata"`
	ModelShouldRespond *bool  `json:"model_should_respond"`
}

func (t *Tool) Name() string { return "publish_event" }

func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var input Input
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return nil, err
	}
	if strings.TrimSpace(input.Text) == "" {
		return nil, fmt.Errorf("textにイベントの本文を指定してください")
	}
	if input.ModelShouldRespond == nil {
		return nil, fmt.Errorf("model_should_respondにtrueまたはfalseを指定してください")
	}
	var metadata map[string]any
	if err := json.Unmarshal([]byte(input.Metadata), &metadata); err != nil || metadata == nil {
		return nil, fmt.Errorf("metadataはJSONオブジェクトの文字列で指定してください。データがなければ{}を指定してください")
	}
	// 発行する入力への対応は引数で決める。呼び出し元スケジュールの実行結果を
	// 発話させないためのhistory_onlyを、この入力には引き継がない。
	if err := publish(ctx, t.Deliver, Source, input.Title, input.Text, metadata, types.ConversationFlags{ModelShouldRespond: *input.ModelShouldRespond, Subscribable: true, RetainTitleOnly: true}); err != nil {
		return nil, err
	}
	return map[string]any{"accepted": true}, nil
}

// publish は発行元にかかわらず、既存のGatewayへイベントの記録と購読データを渡す。
func publish(ctx context.Context, deliver func(context.Context, types.ConversationInput) error, source, title, text string, metadata map[string]any, flags types.ConversationFlags) error {
	return deliver(types.WithScheduleMetadata(ctx, metadata), types.ConversationInput{
		Role: types.RoleSystem, Source: source, Title: title, External: true,
		Record:            types.ConversationRecord{Text: text},
		ConversationFlags: flags,
	})
}

func (t *Tool) Definition() map[string]any {
	return map[string]any{
		"type": "function", "name": t.Name(), "strict": true,
		"tags":        []string{"システム"},
		"description": "アプリの会話にイベントを今すぐ発行します。履歴に保存され、画面にも表示されます。model_should_respond=trueならAIに判断・対応を依頼し、falseなら参考情報として会話に追加します。どちらの場合もsource=custom_eventを購読するスケジュールが実行されます。日時を予約する機能ではありません。後で発行するときはpublish_event({...})を呼ぶevent引数付きの自作アクションをregister_scheduleで紐付けます。戻り値は受付結果で、AIや購読スケジュールの処理完了は待ちません。購読スケジュールから同じイベントを発行すると再発火します。",
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"title":                map[string]any{"type": "string", "description": "発行元が「イベント名: 見出し」の形式で組み立てた、画面にそのまま表示するタイトル。例: 会議通知: 開始5分前。"},
				"text":                 map[string]any{"type": "string", "description": "AIに渡すイベントの本文。AIの判断に必要な情報はすべてここに含める。"},
				"metadata":             map[string]any{"type": "string", "description": "購読スケジュールの条件判定に使うJSONオブジェクトの文字列。例: {\"kind\":\"meeting_before_start\",\"calendar_event_id\":\"abc\"}。データがなければ{}。AIには本文だけが渡る。"},
				"model_should_respond": map[string]any{"type": "boolean", "description": "このイベントにAIの判断・対応が必要ならtrue。情報追加と購読スケジュールの実行だけならfalse。"},
			},
			"required": []string{"title", "text", "metadata", "model_should_respond"}, "additionalProperties": false,
		},
	}
}

func (t *Tool) Title(args map[string]any) string {
	title, _ := args["title"].(string)
	return title
}

var _ tools.Handler = (*Tool)(nil)
var _ tools.DefinitionProvider = (*Tool)(nil)
