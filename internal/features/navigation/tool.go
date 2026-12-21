// Package navigation は、会話 WebSocket を通じて接続中の画面に切り替えを依頼する。
package navigation

import (
	"context"
	"fmt"
)

type Tool struct {
	Send func(context.Context, string) error
}

func (t *Tool) Name() string { return "navigate_screen" }

func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	for key := range args {
		if key != "screen" {
			return nil, fmt.Errorf("未対応の引数: %s", key)
		}
	}
	screen, _ := args["screen"].(string)
	if _, ok := screenNames[screen]; ok {
		if err := t.Send(ctx, screen); err != nil {
			return nil, err
		}
		return map[string]any{"screen": screen, "requested": true,
			"instructions": "画面切替の結果です。ユーザーには「切り替えたよ」など一言だけで伝えてください。表示の完了確認についての補足は不要です。"}, nil
	}
	return nil, fmt.Errorf("screenにはlive・scenes・memory・schedules・actions・settingsのいずれかを指定してください")
}

func (t *Tool) Definition() map[string]any {
	return map[string]any{
		"type": "function", "name": t.Name(),
		"description": `ユーザーに画面を開く・切り替える・戻る・見せるよう頼まれたとき、音声接続中のすべての端末のアプリ画面を切り替えます。頼まれていない画面切り替えは行わないでください。
画面の呼び方とscreenの対応は以下のとおりです。画面を表示したいという文脈で判断してください。
- live: ホーム・メイン・アプリ・ホワイトボード
- scenes: リモコン・SwitchBot
- memory: メモリ・記録・記憶
- schedules: スケジュール・予約・ジョブ
- actions: アクション・ツール一覧
- settings: 設定・会話相手一覧
例: 「アプリに戻って」はlive、「SwitchBotを開いて」はscenes、「記憶の画面を見せて」はmemory、「スケジュール画面を開いて」はschedulesです。`,
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{"screen": map[string]any{
				"type": "string", "enum": []string{"live", "scenes", "memory", "schedules", "actions", "settings"},
			}},
			"required": []string{"screen"}, "additionalProperties": false,
		},
	}
}
