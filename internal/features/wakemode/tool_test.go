package wakemode

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

// 会話からまどろみモードを切り替えられ、廃止した判定設定は受け付けない。
func TestSetWakeModeOnlySwitchesRequired(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "mode.json"), DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	tool := &Tool{Store: store}
	run := func(raw string) error {
		var args map[string]any
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			t.Fatal(err)
		}
		_, err := tool.Run(context.Background(), args)
		return err
	}
	if err := run(`{"required":true}`); err != nil || !store.Snapshot(time.Now()).Required {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"required":true,"words":["ねえ"]}`, `{"required":true,"min_similarity":0.6}`, `{"required":"true"}`} {
		if err := run(raw); err == nil {
			t.Fatal("不正な引数を受理しました", raw)
		}
	}
}
