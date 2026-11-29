package wakemode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDozingAndAwakeLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mode.json")
	s, err := NewStore(path, DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if mode := s.Wake(now); mode.Required || mode.Awake || mode.Gated() {
		t.Fatal(mode)
	}
	s.SetRequired(true, now)
	if !s.Snapshot(now).Gated() {
		t.Fatal("設定直後はまどろみ状態です")
	}
	s.Touch(now)
	if !s.Snapshot(now).Gated() {
		t.Fatal("会話のないまどろみから再開しました")
	}
	mode := s.Wake(now)
	if !mode.Awake || mode.Gated() || !mode.AwakeUntil.Equal(now.Add(time.Minute)) {
		t.Fatal(mode)
	}
	s.Touch(now.Add(50 * time.Second))
	if s.Snapshot(now.Add(109 * time.Second)).Gated() {
		t.Fatal("最後の会話から1分以内に終了しました")
	}
	if !s.Snapshot(now.Add(110 * time.Second)).Gated() {
		t.Fatal("1分後にまどろみに戻りません")
	}
	s.Touch(now.Add(111 * time.Second))
	if !s.Snapshot(now.Add(111 * time.Second)).Gated() {
		t.Fatal("期限後の会話で再開しました")
	}
	s.Wake(now.Add(120 * time.Second))
	restored, err := NewStore(path, DefaultSettings())
	if err != nil || !restored.Snapshot(now).Gated() {
		t.Fatal("半覚醒状態を永続化しました", err)
	}
	s.SetRequired(false, now.Add(121*time.Second))
	if mode := s.Snapshot(now.Add(122 * time.Second)); mode.Awake || mode.Gated() || mode.Required {
		t.Fatal(mode)
	}
}

func TestLegacySettingsOnlyRestoreRequired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mode.json")
	os.WriteFile(path, []byte(`{"required":true,"words":["起きて"],"min_similarity":0.9}`), 0600)
	s, err := NewStore(path, DefaultSettings())
	if err != nil || !s.Snapshot(time.Now()).Gated() {
		t.Fatal(err)
	}
	s.SetRequired(true, time.Now())
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "words") {
		t.Fatal(err, string(data))
	}
}

func TestTimeoutMustBePositive(t *testing.T) {
	for _, timeout := range []time.Duration{0, -time.Second} {
		if _, err := NewStore(filepath.Join(t.TempDir(), "mode.json"), Settings{ConversationTimeout: timeout}); err == nil {
			t.Fatal("不正な継続時間を受理しました")
		}
	}
}
