package ttsselection

import (
	"context"
	"fmt"

	"github.com/tetetratra/smart-speaker/internal/components/tts"
)

type Tool struct {
	Selector *tts.Selector
	ReadOnly bool
}

func (t *Tool) Name() string {
	if t.ReadOnly {
		return "get_tts"
	}
	return "set_tts"
}

func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	selection := t.Selector.Snapshot()
	if t.ReadOnly {
		if len(args) > 0 {
			return nil, fmt.Errorf("引数は指定しません")
		}
	} else {
		for key := range args {
			if key != "provider" {
				return nil, fmt.Errorf("未対応の引数: %s", key)
			}
		}
		provider, ok := args["provider"].(string)
		if !ok {
			return nil, fmt.Errorf("providerにTTSのIDを文字列で指定してください")
		}
		var err error
		selection, err = t.Selector.Select(provider)
		if err != nil {
			return nil, err
		}
	}
	return map[string]any{"provider": selection.Provider, "providers": selection.Providers}, nil
}

func (t *Tool) Definition() map[string]any {
	props := map[string]any{}
	required := []string{}
	description := "TTS（読み上げ音声の合成サービス）の現在の選択と、切り替え可能なTTSのID・表示名を取得します。"
	if !t.ReadOnly {
		description = "ユーザーの依頼に従ってTTS（読み上げ音声の合成サービス）の種類を切り替えます。get_ttsで取得したIDをproviderに指定してください。切り替え後に生成を始める読み上げ音声から適用され、生成済み・生成中の音声は変更しません。VOICEVOX内の話者・スタイルの変更には対応しません。"
		props["provider"] = map[string]any{"type": "string", "description": "get_ttsで取得したTTSのID"}
		required = []string{"provider"}
	}
	return map[string]any{"type": "function", "tags": []string{"会話", "システム"}, "name": t.Name(), "description": description,
		"parameters": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}
