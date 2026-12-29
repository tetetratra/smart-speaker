package globalsettings

import (
	"os"
	"path/filepath"
	"testing"
)

// 従来の4ファイルを移行せず、一つのStoreへ読み込み、値ごとのファイルへ同じ形式で書き戻す。
func TestSettingsRestoreAndNotifyIndependently(t *testing.T) {
	dir := t.TempDir()
	paths := Paths{
		WakeMode: filepath.Join(dir, "wake-mode.json"), Theme: filepath.Join(dir, "theme.json"),
		Volume: filepath.Join(dir, "playback-volume.json"), TTS: filepath.Join(dir, "tts.json"),
	}
	for path, raw := range map[string]string{paths.WakeMode: `{"required":true,"words":["旧設定"]}`, paths.Theme: `{"mode":"dark"}`, paths.Volume: `{"level":"quiet"}`, paths.TTS: `{"provider":"first"}`} {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := NewStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	if !s.WakeRequired() || s.Theme() != Dark || s.Volume() != "quiet" || s.TTSProvider() != "first" {
		t.Fatal("設定を復元できない")
	}
	theme, stopTheme := s.SubscribeTheme()
	defer stopTheme()
	volume, stopVolume := s.SubscribeVolume()
	defer stopVolume()
	if err := s.SetTheme(Light); err != nil {
		t.Fatal(err)
	}
	select {
	case <-theme:
	default:
		t.Fatal("テーマの通知がない")
	}
	select {
	case <-volume:
		t.Fatal("テーマが音量の通知を発生")
	default:
	}
	s.SetVolume("boost")
	select {
	case <-volume:
	default:
		t.Fatal("音量の通知がない")
	}
	select {
	case <-theme:
		t.Fatal("音量がテーマの通知を発生")
	default:
	}
	if err := s.SetWakeRequired(false); err != nil {
		t.Fatal(err)
	}
	s.SetTTSProvider("second")
	restored, err := NewStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	if restored.WakeRequired() || restored.Theme() != Light || restored.Volume() != "boost" || restored.TTSProvider() != "second" {
		t.Fatal("変更後の4設定を復元できない")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 4 {
		t.Fatal(files, err)
	}
}

func TestExistingFailurePoliciesStayDifferent(t *testing.T) {
	// 保存先がディレクトリではない場合、保存はできない。メモリ上への反映は従来どおり。
	parent := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(parent, []byte("not directory"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &Store{paths: Paths{
		WakeMode: filepath.Join(parent, "wake-mode.json"), Theme: filepath.Join(parent, "theme.json"),
		Volume: filepath.Join(parent, "playback-volume.json"), TTS: filepath.Join(parent, "tts.json"),
	}}
	if err := s.SetWakeRequired(true); err == nil || s.WakeRequired() {
		t.Fatal("まどろみ設定が保存失敗時にも変わった")
	}
	if err := s.SetTheme(Dark); err == nil || s.Theme() != Light {
		t.Fatal("テーマが保存失敗時にも変わった")
	}
	s.SetVolume("boost")
	s.SetTTSProvider("other")
	if s.Volume() != "boost" || s.TTSProvider() != "other" {
		t.Fatal("音量/TTSの変更が保存失敗で止まった")
	}
}
