package wakemode

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDozingAndAwakeLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mode.json")
	s, err := newTestWakeStore(path, DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if mode := s.Wake(); mode.Required || mode.Awake || mode.Gated() {
		t.Fatal("通常モードでは半覚醒になりません", mode)
	}
	s.SetRequired(true)
	if !s.Snapshot().Gated() {
		t.Fatal("設定直後はまどろみ状態です")
	}
	if mode := s.Wake(); !mode.Awake || mode.Gated() {
		t.Fatal(mode)
	}
	// まどろみに戻すのは会話の時計で、半覚醒の継続時間だけ会話がなかったら DozeAction が呼ばれる。
	doze := DozeAction{Store: s}
	if doze.After() != 3*time.Minute {
		t.Fatal(doze.After())
	}
	doze.Run(context.Background())
	if !s.Snapshot().Gated() {
		t.Fatal("まどろみに戻りません")
	}
	s.Wake()
	restored, err := newTestWakeStore(path, DefaultSettings())
	if err != nil || !restored.Snapshot().Gated() {
		t.Fatal("半覚醒状態を永続化しました", err)
	}
	s.SetRequired(false)
	if mode := s.Snapshot(); mode.Awake || mode.Gated() || mode.Required {
		t.Fatal(mode)
	}
}

func TestLegacySettingsOnlyRestoreRequired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mode.json")
	os.WriteFile(path, []byte(`{"required":true,"words":["起きて"],"min_similarity":0.9}`), 0600)
	s, err := newTestWakeStore(path, DefaultSettings())
	if err != nil || !s.Snapshot().Gated() {
		t.Fatal(err)
	}
	s.SetRequired(true)
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "words") {
		t.Fatal(err, string(data))
	}
}

func TestTimeoutMustBePositive(t *testing.T) {
	for _, timeout := range []time.Duration{0, -time.Second} {
		if _, err := newTestWakeStore(filepath.Join(t.TempDir(), "mode.json"), Settings{ConversationTimeout: timeout}); err == nil {
			t.Fatal("不正な継続時間を受理しました")
		}
	}
}
