package theme

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

// 既定はライトで、切り替えた値は保存され、購読者に通知される。
func TestStoreSavesAndNotifies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theme.json")
	store, err := globalsettings.NewStore(globalsettings.Paths{Theme: path})
	if err != nil || store.Theme() != globalsettings.Light {
		t.Fatal(err, store.Theme())
	}
	changed, unsubscribe := store.SubscribeTheme()
	defer unsubscribe()
	if err := store.SetTheme(globalsettings.Dark); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	default:
		t.Fatal("通知されていません")
	}
	restored, err := globalsettings.NewStore(globalsettings.Paths{Theme: path})
	if err != nil || restored.Theme() != globalsettings.Dark {
		t.Fatal(err, restored.Theme())
	}
	if err := store.SetTheme("system"); err == nil || store.Theme() != globalsettings.Dark {
		t.Fatal("不正な値を受理しました")
	}
}

// ツールは mode だけを受け付ける。
func TestToolSwitchesMode(t *testing.T) {
	store, _ := globalsettings.NewStore(globalsettings.Paths{Theme: filepath.Join(t.TempDir(), "theme.json")})
	tool := &Tool{Store: store}
	if _, err := tool.Run(context.Background(), map[string]any{"mode": "dark"}); err != nil || store.Theme() != globalsettings.Dark {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{{}, {"mode": true}, {"mode": "light", "extra": 1}} {
		if _, err := tool.Run(context.Background(), args); err == nil {
			t.Fatal("不正な引数を受理しました", args)
		}
	}
}
