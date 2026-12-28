package display

import (
	"context"
	"fmt"

	"github.com/tetetratra/smart-speaker/internal/tools/execution"
)

// CaptureDeviceTool は画面・カメラの取得先を、設定画面と同じ端末ストアで確認・選択する。
type CaptureDeviceTool struct {
	Store    *Store
	Feature  Feature
	ReadOnly bool
}

func (t *CaptureDeviceTool) Name() string {
	prefix := "select_"
	if t.ReadOnly {
		prefix = "list_"
	}
	if t.Feature == Screen {
		if t.ReadOnly {
			return prefix + "screen_capture_devices"
		}
		return prefix + "screen_capture_device"
	}
	if t.ReadOnly {
		return prefix + "camera_devices"
	}
	return prefix + "camera_device"
}

func (t *CaptureDeviceTool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	if t.Feature != Camera && t.Feature != Screen {
		return nil, fmt.Errorf("未対応の画像取得機能です")
	}
	if t.ReadOnly {
		if len(args) != 0 {
			return nil, fmt.Errorf("引数は指定しません")
		}
		return t.result(), nil
	}
	ctx, cancel, allowed := execution.UserInitiatedContext(ctx)
	defer cancel()
	if !allowed {
		return nil, fmt.Errorf("取得先を切り替えるには本人の直接の依頼が必要です")
	}
	if len(args) != 1 {
		return nil, fmt.Errorf("nameを指定してください")
	}
	feature := t.Feature
	name, exists := args["name"]
	if !exists {
		return nil, fmt.Errorf("nameには端末名またはnull（自動）を指定してください")
	}
	id := ""
	if name != nil {
		target, ok := name.(string)
		if !ok || target == "" {
			return nil, fmt.Errorf("nameには端末名またはnull（自動）を指定してください")
		}
		for _, device := range t.Store.Routes("").Devices {
			if device.Name == target && device.Priorities[feature] > 0 {
				if id != "" {
					return nil, fmt.Errorf("同名の取得可能な端末が複数あります")
				}
				id = device.ID
			}
		}
		if id == "" {
			return nil, fmt.Errorf("%qで指定の画像取得機能を利用できません。%sで確認してください", target, (&CaptureDeviceTool{Feature: feature, ReadOnly: true}).Name())
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 同じ公開IDの選択入口で、切断・許可解除後の選択も拒否する。
	if err := t.Store.SelectFeature(feature, id); err != nil {
		return nil, err
	}
	return t.result(), nil
}

func (t *CaptureDeviceTool) result() map[string]any {
	routes := t.Store.Routes("")
	route := routes.Features[t.Feature]
	devices := []map[string]any{}
	var active, selected any
	for _, device := range routes.Devices {
		priority := device.Priorities[t.Feature]
		if priority == 0 {
			continue
		}
		devices = append(devices, map[string]any{"name": device.Name, "priority": priority})
		if device.ID == route.Active {
			active = device.Name
		}
		if device.ID == route.Selected {
			selected = device.Name
		}
	}
	return map[string]any{"devices": devices, "active": active, "selected": selected}
}

func (t *CaptureDeviceTool) Definition() map[string]any {
	props := map[string]any{}
	required := []string{}
	label, capture, tag := "カメラ", "capture_camera", "カメラ"
	if t.Feature == Screen {
		label, capture, tag = "画面キャプチャ", "capture_screen", "ブラウザ"
	}
	description := fmt.Sprintf("%sについて、本人が画像共有を許可して現在利用できる端末名、優先順位（1が最新）、実際の取得先（active）、手動選択先（selected、nullなら自動）を確認します。画像の取得や共有許可の変更は行いません。", label)
	if !t.ReadOnly {
		listName := (&CaptureDeviceTool{Feature: t.Feature, ReadOnly: true}).Name()
		description = fmt.Sprintf("ユーザーが明示的に%sの取得先を指定・切り替え・自動選択に戻すよう依頼したときだけ、その機能を受け持つ端末を選択します。nameには%sで確認できる、共有許可中の端末名を指定します。nullなら自動（最新接続）に戻ります。選択中の端末が切断・許可解除されたら自動に戻ります。画像を撮影するツールではなく、共有許可や他の機能の取得先、音声端末も変更しません。単に撮影を頼まれただけなら取得先を変えず%sを使ってください。", label, listName, capture)
		props = map[string]any{
			"name": map[string]any{"type": []string{"string", "null"}, "description": "共有許可中の端末名。nullなら自動選択。"},
		}
		required = []string{"name"}
	}
	return map[string]any{"type": "function", "tags": []string{tag}, "name": t.Name(), "description": description, "parameters": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}
