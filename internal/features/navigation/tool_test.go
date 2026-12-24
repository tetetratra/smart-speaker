package navigation

import (
	"context"
	"testing"
)

func TestToolRun(t *testing.T) {
	var target string
	tool := &Tool{Send: func(_ context.Context, screen string) error { target = screen; return nil }}
	for _, screen := range []string{"live", "memory", "schedules", "actions", "settings"} {
		t.Run(screen, func(t *testing.T) {
			out, err := tool.Run(context.Background(), map[string]any{"screen": screen})
			if err != nil || target != screen || out["screen"] != screen || out["requested"] != true {
				t.Fatalf("画面切替の依頼が不正です: %v, %v", out, err)
			}
		})
	}
	for _, args := range []map[string]any{
		{}, {"screen": "unknown"}, {"screen": "participants"}, {"screen": 1}, {"screen": "https://example.com"},
		{"screen": "scenes"}, {"screen": "actions", "url": "/"},
	} {
		if out, err := tool.Run(context.Background(), args); err == nil || out != nil {
			t.Fatalf("不正な引数を受け付けました: %v", args)
		}
	}
}
