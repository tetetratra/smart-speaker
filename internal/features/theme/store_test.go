package theme

import (
	"context"
	"path/filepath"
	"testing"
)

// 既定はライトで、切り替えた値は保存され、購読者に通知される。
func TestStoreSavesAndNotifies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "theme.json")
	store, err := NewStore(path)
	if err != nil || store.Mode() != Light {
		t.Fatal(err, store.Mode())
	}
	changed, unsubscribe := store.Subscribe()
	defer unsubscribe()
	if err := store.SetMode(Dark); err != nil {
		t.Fatal(err)
	}
	select {
	case <-changed:
	default:
		t.Fatal("通知されていません")
	}
	restored, err := NewStore(path)
	if err != nil || restored.Mode() != Dark {
		t.Fatal(err, restored.Mode())
	}
	if err := store.SetMode("system"); err == nil || store.Mode() != Dark {
		t.Fatal("不正な値を受理しました")
	}
}

// ツールは mode だけを受け付ける。
func TestToolSwitchesMode(t *testing.T) {
	store, _ := NewStore(filepath.Join(t.TempDir(), "theme.json"))
	tool := &Tool{Store: store}
	if _, err := tool.Run(context.Background(), map[string]any{"mode": "dark"}); err != nil || store.Mode() != Dark {
		t.Fatal(err)
	}
	for _, args := range []map[string]any{{}, {"mode": true}, {"mode": "light", "extra": 1}} {
		if _, err := tool.Run(context.Background(), args); err == nil {
			t.Fatal("不正な引数を受理しました", args)
		}
	}
}
