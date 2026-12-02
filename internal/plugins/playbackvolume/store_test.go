package playbackvolume

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreSetAndStep(t *testing.T) {
	var store Store
	if got := store.Level(); got != Default {
		t.Fatalf("初期値 = %s、期待値は%s", got, Default)
	}
	changed, unsubscribe := store.Subscribe()
	defer unsubscribe()

	if previous, ok := store.Set("normal"); !ok || previous != Default || store.Level() != "normal" {
		t.Fatalf("Setが反映されない: previous=%s ok=%v level=%s", previous, ok, store.Level())
	}
	select {
	case <-changed:
	default:
		t.Fatal("変更が通知されない")
	}
	if _, ok := store.Set("loud"); ok || store.Level() != "normal" {
		t.Fatal("段階にない値を受け付けた")
	}

	if previous, current := store.Step(-1); previous != "normal" || current != "low" {
		t.Fatalf("1段階下げられない: %s -> %s", previous, current)
	}
	// 端では止まり、変わらなければ通知しない。
	store.Step(-10)
	<-changed
	if previous, current := store.Step(-1); previous != "mute" || current != "mute" {
		t.Fatalf("下端で止まらない: %s -> %s", previous, current)
	}
	select {
	case <-changed:
		t.Fatal("変わっていないのに通知した")
	default:
	}
	if _, current := store.Step(10); current != "boost" {
		t.Fatalf("上端で止まらない: %s", current)
	}
}

// 変えた音量はファイルに保存され、作り直したStoreに引き継がれる。
func TestStorePersistsLevel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "playback-volume.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Level(); got != Default {
		t.Fatalf("保存がないときの音量 = %s、期待値は%s", got, Default)
	}
	store.Set("quiet")
	store.Step(-1)
	reopened, err := NewStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Level(); got != "mute" {
		t.Fatalf("再起動後の音量 = %s、期待値はmute", got)
	}

	if err := os.WriteFile(path, []byte(`{"level":"loud"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStore(path); err == nil {
		t.Fatal("不正な音量の保存を受け付けた")
	}
}
