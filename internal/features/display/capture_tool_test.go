package display

import (
	"context"
	"reflect"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/tools/execution"
)

func TestCaptureDeviceToolsListSelectAndKeepOtherRoutes(t *testing.T) {
	s := NewStore()
	s.Register("one", "one", "iPhone")
	s.SetAvailable("one", Screen, true)
	s.SetAvailable("one", Camera, true)
	s.Register("two", "two", "iPad")
	s.SetAvailable("two", Screen, true)
	s.SetAvailable("two", Camera, true)
	s.Register("audio", "audio", "PC")
	s.SetAvailable("audio", Voice, true)
	s.SetAvailable("audio", Browser, true)
	ctx := execution.WithUserInitiated(t.Context())
	getRoute := func(feature Feature, selected, active any, devices int) {
		t.Helper()
		list := &CaptureDeviceTool{Store: s, Feature: feature, ReadOnly: true}
		r, err := list.Run(t.Context(), map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		route := r
		if !reflect.DeepEqual(route["selected"], selected) || !reflect.DeepEqual(route["active"], active) || len(route["devices"].([]map[string]any)) != devices {
			t.Fatal(route)
		}
	}
	getRoute(Camera, nil, "iPad", 2)
	getRoute(Screen, nil, "iPad", 2)
	for _, feature := range []Feature{Camera, Screen} {
		selectTool := &CaptureDeviceTool{Store: s, Feature: feature}
		if _, err := selectTool.Run(ctx, map[string]any{"name": "iPhone"}); err != nil {
			t.Fatal(err)
		}
		getRoute(feature, "iPhone", "iPhone", 2)
		if s.Resolve(feature) != "one" {
			t.Fatal("端末ストアの選択が反映されない")
		}
		if s.Active() != "audio" || s.Resolve(Browser) != "audio" {
			t.Fatal("別機能の選択を変えた")
		}
	}
	// 画面だけを自動に戻す。カメラはそのまま。
	selectTool := &CaptureDeviceTool{Store: s, Feature: Screen}
	if _, err := selectTool.Run(ctx, map[string]any{"name": nil}); err != nil {
		t.Fatal(err)
	}
	getRoute(Screen, nil, "iPad", 2)
	getRoute(Camera, "iPhone", "iPhone", 2)
	s.SetAvailable("one", Camera, false)
	getRoute(Camera, nil, "iPad", 1)
	getRoute(Screen, nil, "iPad", 2)
	// 再許可しても手動選択は復活しない。
	s.SetAvailable("one", Camera, true)
	getRoute(Camera, nil, "iPad", 2)
}

func TestCaptureDeviceToolRejectsUnavailableAndUnapprovedSelection(t *testing.T) {
	s := NewStore()
	s.Register("phone", "phone", "iPhone")
	s.SetAvailable("phone", Camera, true)
	s.Register("pc", "pc", "PC")
	s.SetAvailable("pc", Voice, true)
	capture := &CaptureDeviceTool{Store: s, Feature: Camera}
	ctx := execution.WithUserInitiated(t.Context())
	for _, args := range []map[string]any{
		{}, {"feature": "camera"}, {"feature": "screen", "name": "iPhone"},
		{"name": ""}, {"name": "unknown"}, {"name": "PC"}, {"name": 1}, {"name": nil, "unexpected": true},
	} {
		if _, err := capture.Run(ctx, args); err == nil {
			t.Fatal("不正な選択を受理", args)
		}
	}
	args := map[string]any{"name": "iPhone"}
	if _, err := capture.Run(context.Background(), args); err == nil {
		t.Fatal("本人操作ではない実行を受理")
	}
	ended := make(chan struct{})
	close(ended)
	if _, err := capture.Run(execution.WithUserInitiated(t.Context(), ended), args); err == nil {
		t.Fatal("終了した依頼を受理")
	}
	screen := &CaptureDeviceTool{Store: s, Feature: Screen}
	if _, err := screen.Run(ctx, args); err == nil {
		t.Fatal("画面共有未許可の端末を選択")
	}
	if s.Routes("").Features[Camera].Selected != "" || s.Active() != "pc" {
		t.Fatal("選択状態が変わった")
	}
	list := &CaptureDeviceTool{Store: s, Feature: Camera, ReadOnly: true}
	if _, err := list.Run(ctx, map[string]any{"feature": "camera"}); err == nil {
		t.Fatal("一覧に引数を受理")
	}
}
