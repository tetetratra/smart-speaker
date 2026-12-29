package playbackvolume

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
)

func TestStoreSetAndStep(t *testing.T) {
	var store globalsettings.Store
	if got := store.Volume(); got != globalsettings.DefaultVolume {
		t.Fatalf("初期値 = %s、期待値は%s", got, globalsettings.DefaultVolume)
	}
	changed, unsubscribe := store.SubscribeVolume()
	defer unsubscribe()

	if previous, ok := store.SetVolume("normal"); !ok || previous != globalsettings.DefaultVolume || store.Volume() != "normal" {
		t.Fatalf("Setが反映されない: previous=%s ok=%v level=%s", previous, ok, store.Volume())
	}
	select {
	case <-changed:
	default:
		t.Fatal("変更が通知されない")
	}
	if _, ok := store.SetVolume("loud"); ok || store.Volume() != "normal" {
		t.Fatal("段階にない値を受け付けた")
	}

	if previous, current := store.StepVolume(-1); previous != "normal" || current != "low" {
		t.Fatalf("1段階下げられない: %s -> %s", previous, current)
	}
	// 端では止まり、変わらなければ通知しない。
	store.StepVolume(-10)
	<-changed
	if previous, current := store.StepVolume(-1); previous != "mute" || current != "mute" {
		t.Fatalf("下端で止まらない: %s -> %s", previous, current)
	}
	select {
	case <-changed:
		t.Fatal("変わっていないのに通知した")
	default:
	}
	if _, current := store.StepVolume(10); current != "boost" {
		t.Fatalf("上端で止まらない: %s", current)
	}
}

// 変えた音量はファイルに保存され、作り直したStoreに引き継がれる。
func TestStorePersistsLevel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "playback-volume.json")
	store, err := globalsettings.NewStore(globalsettings.Paths{Volume: path})
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Volume(); got != globalsettings.DefaultVolume {
		t.Fatalf("保存がないときの音量 = %s、期待値は%s", got, globalsettings.DefaultVolume)
	}
	store.SetVolume("quiet")
	store.StepVolume(-1)
	reopened, err := globalsettings.NewStore(globalsettings.Paths{Volume: path})
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Volume(); got != "mute" {
		t.Fatalf("再起動後の音量 = %s、期待値はmute", got)
	}

	if err := os.WriteFile(path, []byte(`{"level":"loud"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := globalsettings.NewStore(globalsettings.Paths{Volume: path}); err == nil {
		t.Fatal("不正な音量の保存を受け付けた")
	}
}
