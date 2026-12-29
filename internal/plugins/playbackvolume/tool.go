package playbackvolume

import (
	"context"
	"fmt"

	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

// Toolは接続中の全端末の再生音量を一律に切り替える。
type Tool struct {
	Store *globalsettings.Store
}

func (t *Tool) Name() string { return "set_playback_volume" }

func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	for key := range args {
		if key != "level" {
			return nil, fmt.Errorf("未対応の引数: %s", key)
		}
	}
	level, _ := args["level"].(string)
	var previous, current string
	switch level {
	case "up":
		previous, current = t.Store.StepVolume(1)
	case "down":
		previous, current = t.Store.StepVolume(-1)
	default:
		var ok bool
		if previous, ok = t.Store.SetVolume(level); !ok {
			return nil, fmt.Errorf("levelにはmute・quiet・low・normal・boost・up・downのいずれかを指定してください")
		}
		current = level
	}
	return map[string]any{"previous": previous, "level": current}, nil
}

func (t *Tool) Definition() map[string]any {
	levels := append(append([]string{}, globalsettings.VolumeLevels...), "up", "down")
	return map[string]any{
		"type": "function",
		"tags": []string{"会話", "システム"},
		"name": t.Name(),
		"description": "接続中のすべての端末の再生音量を一律に切り替えます。" +
			"ユーザーから音量の変更をはっきり頼まれたときだけ使ってください。周囲の状況や会話の内容から判断して、頼まれていないのに音量を変えてはいけません。" +
			"levelは小さい順にmute（0倍・無音）、quiet（0.3倍）、low（0.6倍）、normal（1倍）、boost（1.5倍・最大）です。" +
			"「上げて」「下げて」のように段階を言われなかった場合は、upかdownで1段階だけ動かします。端ではそれ以上動きません。",
		"parameters": map[string]any{
			"type":                 "object",
			"properties":           map[string]any{"level": map[string]any{"type": "string", "enum": levels}},
			"required":             []string{"level"},
			"additionalProperties": false,
		},
	}
}

// GetToolは、接続中の全端末で共通の今の再生音量を返す。
// 画面のスライダーでの変更は会話の履歴に残らないため、AI が今の音量を知るのに使う。
type GetTool struct {
	Store *globalsettings.Store
}

func (t *GetTool) Name() string { return "get_playback_volume" }

func (t *GetTool) Run(_ context.Context, args map[string]any) (map[string]any, error) {
	if len(args) > 0 {
		return nil, fmt.Errorf("引数は指定しません")
	}
	return map[string]any{"level": t.Store.Volume()}, nil
}

func (t *GetTool) Definition() map[string]any {
	return map[string]any{
		"type": "function",
		"tags": []string{"会話", "システム"},
		"name": t.Name(),
		"description": "接続中のすべての端末で共通の、今の再生音量を取得します。" +
			"画面からも変えられるため、会話の履歴にある音量が今の音量とは限りません。" +
			"levelは小さい順にmute（0倍・無音）、quiet（0.3倍）、low（0.6倍）、normal（1倍）、boost（1.5倍・最大）のいずれかです。",
		"parameters": map[string]any{
			"type": "object", "properties": map[string]any{},
			"required": []string{}, "additionalProperties": false,
		},
	}
}
