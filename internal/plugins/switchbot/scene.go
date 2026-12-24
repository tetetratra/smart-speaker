package switchbot

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/tools"
)

const sceneToolName = "switchbot_execute_scene"
const sceneListToolName = "switchbot_list_scenes"

var errNotConfigured = errors.New("SwitchBot が設定されていません")

type SceneTool struct {
	client *Client
}

func NewScene(client *Client) *SceneTool {
	if client == nil {
		return nil
	}
	return &SceneTool{client: client}
}

func (t *SceneTool) Name() string { return sceneToolName }

// シーンの自作アクションがAI向けの入口となる。
func (t *SceneTool) AICallable() bool { return false }

func (t *SceneTool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	if t.client == nil {
		return nil, errNotConfigured
	}
	sceneName, _ := args["scene_name"].(string)
	sceneName = strings.TrimSpace(sceneName)
	if sceneName == "" {
		return nil, fmt.Errorf("scene_name を文字列で指定してください。引数の検証で中止し、外部操作は実行していません")
	}
	scenes, err := t.client.ListScenes(ctx)
	if err != nil {
		return nil, fmt.Errorf("シーン一覧の取得に失敗しました。外部操作は実行していません: %w", err)
	}
	var sceneID string
	for _, scene := range scenes {
		if scene.SceneName != sceneName {
			continue
		}
		if sceneID != "" {
			return nil, fmt.Errorf("同じ名前のシーンが複数あります: %s。外部操作は実行していません", sceneName)
		}
		sceneID = scene.SceneID
	}
	if sceneID == "" {
		return nil, fmt.Errorf("未登録のシーン名です: %s。外部操作は実行していません。switchbot_list_scenes で最新の名前を確認してください", sceneName)
	}
	return t.client.ExecuteScene(ctx, sceneID)
}

func (t *SceneTool) Definition() map[string]any {
	return map[string]any{
		"type":        "function",
		"name":        sceneToolName,
		"description": "SwitchBotに登録済みのシーンを、最新の名前との完全一致で実行します。シーン名はswitchbot_list_scenesで確認できます。",
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"scene_name": map[string]any{
					"type":        "string",
					"description": "SwitchBotに登録されたシーン名",
				},
			},
			"required":             []string{"scene_name"},
			"additionalProperties": false,
		},
	}
}

type SceneListTool struct {
	client *Client
}

func (t *SceneListTool) Name() string { return sceneListToolName }

func (t *SceneListTool) AICallable() bool { return false }

func (t *SceneListTool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	if t.client == nil {
		return nil, errNotConfigured
	}
	if len(args) != 0 {
		return nil, fmt.Errorf("引数は指定できません")
	}
	scenes, err := t.client.ListScenes(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"scenes": scenes}, nil
}

func (t *SceneListTool) Definition() map[string]any {
	return map[string]any{
		"type":        "function",
		"name":        sceneListToolName,
		"description": "SwitchBotに登録済みの最新のシーン一覧を取得します。結果のscenesは{id,name}の配列です。シーンの実行はしません。",
		"parameters": map[string]any{
			"type":                 "object",
			"properties":           map[string]any{},
			"additionalProperties": false,
		},
	}
}

var _ tools.Handler = (*SceneTool)(nil)
var _ tools.DefinitionProvider = (*SceneTool)(nil)
var _ tools.Handler = (*SceneListTool)(nil)
var _ tools.DefinitionProvider = (*SceneListTool)(nil)

func (t *SceneTool) Title(args map[string]any) string { return asString(args["scene_name"]) }
