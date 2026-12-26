package app

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/tts"
)

// loadFromYAMLはYAML文字列と環境変数からConfigを作る。
func loadFromYAML(t *testing.T, content string, env map[string]string) (Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := readConfigFile(path)
	if err != nil {
		return Config{}, err
	}
	return buildConfig(file, func(name string) string { return env[name] })
}

func mustLoadFromYAML(t *testing.T, content string, env map[string]string) Config {
	t.Helper()
	cfg, err := loadFromYAML(t, content, env)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

var minimalEnv = map[string]string{"OPENAI_API_KEY": "openai"}

func TestBuildConfigRequiresOpenAIAPIKey(t *testing.T) {
	if _, err := loadFromYAML(t, "", map[string]string{}); err == nil {
		t.Fatal("OPENAI_API_KEY 未設定でエラーになりません")
	}
}

func TestReadConfigFileMissingFileUsesDefaults(t *testing.T) {
	file, err := readConfigFile(filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(file, configFile{}) {
		t.Fatalf("file = %+v, want zero value", file)
	}
}

func TestReadConfigFileRejectsUnknownKeys(t *testing.T) {
	if _, err := loadFromYAML(t, "tts:\n  provder: voicevox\n", minimalEnv); err == nil {
		t.Fatal("未知のキーでエラーになりません")
	}
}

func TestReadConfigFileRejectsWrongTypes(t *testing.T) {
	if _, err := loadFromYAML(t, "tts:\n  providers: abc\n", minimalEnv); err == nil {
		t.Fatal("型の誤りでエラーになりません")
	}
}

func TestBuildConfigDefaults(t *testing.T) {
	cfg := mustLoadFromYAML(t, "", minimalEnv)

	checks := map[string][2]string{
		"RealtimeModel":          {cfg.RealtimeModel, "gpt-realtime-2.1"},
		"RealtimeVAD":            {cfg.RealtimeVAD, "semantic_vad"},
		"RealtimeNoiseReduction": {cfg.RealtimeNoiseReduction, "far_field"},
		"RealtimeEndpoint":       {cfg.RealtimeEndpoint, ""},
		"Memory.Model":           {cfg.Memory.Model, "gpt-6.2-sol"},
		"Memory.StorePath":       {cfg.Memory.StorePath, "data/memories.json"},
		"WakeModeStorePath":      {cfg.WakeModeStorePath, "data/wake-mode.json"},
		"ScheduleStorePath":      {cfg.ScheduleStorePath, "data/schedules.json"},
		"ActionStorePath":        {cfg.ActionStorePath, "data/actions.json"},
		"WSAddr":                 {cfg.WSAddr, ":8081"},
		"WebDistDir":             {cfg.WebDistDir, "web/dist"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
	// 音声合成の一覧には既定値を設けない（使うアダプタの URL は config.yaml に必ず書く）。選択の保存先だけ決まる。
	if want := (tts.Config{StorePath: "data/tts.json"}); !reflect.DeepEqual(cfg.TTS, want) {
		t.Errorf("TTS = %+v, want %+v", cfg.TTS, want)
	}
	if cfg.ConversationIdleTimeout != 30*time.Minute {
		t.Errorf("ConversationIdleTimeout = %s", cfg.ConversationIdleTimeout)
	}
	if cfg.ConversationQuietAfter != 5*time.Minute {
		t.Errorf("ConversationQuietAfter = %s", cfg.ConversationQuietAfter)
	}
	if cfg.Memory.HistoryMaxBytes != 300_000 || cfg.Memory.HistoryRetainBytes != 100_000 {
		t.Errorf("Memory = %+v", cfg.Memory)
	}
	if len(cfg.RTCIceAdvertiseIPs) != 0 {
		t.Errorf("RTCIceAdvertiseIPs = %#v", cfg.RTCIceAdvertiseIPs)
	}

}

func TestBuildConfigReadsYAMLValues(t *testing.T) {
	content := `
server:
  ws_addr: ":9090"
  web_dist_dir: dist
rtc:
  ice_advertise_ips: [" 192.168.0.100", "100.64.0.1", ""]
openai:
  realtime:
    model: comparison-model
    vad: server_vad
    endpoint: ws://127.0.0.1:1234
conversation:
  idle_timeout_seconds: 0
  quiet_after_seconds: 120
memory:
  model: gpt-memory
  store_path: /app/data/memories.json
  history_max_bytes: 60000
schedules:
  store_path: /tmp/schedules.json
actions:
  store_path: /tmp/actions.json
tts:
  providers:
    - id: zundamon
      label: VOICEVOX（ずんだもん）
      url: http://tts-voicevox:8080/tts?speaker=1&speed=1.25
      credit: VOICEVOX:ずんだもん
    - id: eleven
      url: http://tts-elevenlabs:8080/tts?voice_id=voice
wake:
  store_path: /tmp/wake.json

`
	cfg := mustLoadFromYAML(t, content, minimalEnv)

	checks := map[string][2]string{
		"WSAddr":            {cfg.WSAddr, ":9090"},
		"WebDistDir":        {cfg.WebDistDir, "dist"},
		"RealtimeModel":     {cfg.RealtimeModel, "comparison-model"},
		"RealtimeVAD":       {cfg.RealtimeVAD, "server_vad"},
		"RealtimeEndpoint":  {cfg.RealtimeEndpoint, "ws://127.0.0.1:1234"},
		"Memory.Model":      {cfg.Memory.Model, "gpt-memory"},
		"Memory.StorePath":  {cfg.Memory.StorePath, "/app/data/memories.json"},
		"ScheduleStorePath": {cfg.ScheduleStorePath, "/tmp/schedules.json"},
		"ActionStorePath":   {cfg.ActionStorePath, "/tmp/actions.json"},
		"WakeModeStorePath": {cfg.WakeModeStorePath, "/tmp/wake.json"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
	wantTTS := tts.Config{StorePath: "/app/data/tts.json", Providers: []tts.ProviderConfig{
		{ID: "zundamon", Label: "VOICEVOX（ずんだもん）", URL: "http://tts-voicevox:8080/tts?speaker=1&speed=1.25", Credit: "VOICEVOX:ずんだもん"},
		{ID: "eleven", URL: "http://tts-elevenlabs:8080/tts?voice_id=voice"},
	}}
	if !reflect.DeepEqual(cfg.TTS, wantTTS) {
		t.Errorf("TTS = %+v, want %+v", cfg.TTS, wantTTS)
	}
	if cfg.ConversationIdleTimeout != 0 {
		t.Errorf("ConversationIdleTimeout = %s, want 0", cfg.ConversationIdleTimeout)
	}
	if cfg.ConversationQuietAfter != 2*time.Minute {
		t.Errorf("ConversationQuietAfter = %s, want 2m", cfg.ConversationQuietAfter)
	}
	if cfg.Memory.HistoryMaxBytes != 60000 || cfg.Memory.HistoryRetainBytes != 60000 {
		t.Errorf("Memory = %+v", cfg.Memory)
	}
	if want := []string{"192.168.0.100", "100.64.0.1"}; !reflect.DeepEqual(cfg.RTCIceAdvertiseIPs, want) {
		t.Errorf("RTCIceAdvertiseIPs = %#v, want %#v", cfg.RTCIceAdvertiseIPs, want)
	}

}

func TestBuildConfigDerivesStorePathsFromMemoryStorePath(t *testing.T) {
	cfg := mustLoadFromYAML(t, "memory:\n  store_path: /app/data/memories.json\n", minimalEnv)
	if cfg.Brain.HistoryCheckpointPath != "/app/data/brain-history-prefix.json" {
		t.Fatalf("brain history checkpoint path = %q", cfg.Brain.HistoryCheckpointPath)
	}
	if cfg.WakeModeStorePath != "/app/data/wake-mode.json" || cfg.ScheduleStorePath != "/app/data/schedules.json" {
		t.Fatalf("store paths = %q, %q", cfg.WakeModeStorePath, cfg.ScheduleStorePath)
	}
	if cfg.WhiteboardStorePath != "/app/data/whiteboard.json" || cfg.WidgetStorePath != "/app/data/widget.json" {
		t.Fatalf("board paths = %q, %q", cfg.WhiteboardStorePath, cfg.WidgetStorePath)
	}
}

func TestBuildConfigHistoryLimits(t *testing.T) {
	for _, tc := range []struct {
		yaml string
		high int
		low  int
	}{
		{"", 300_000, 100_000},
		{"memory:\n  history_max_bytes: 0\n", 300_000, 100_000},
		{"memory:\n  history_max_bytes: -1\n", 300_000, 100_000},
		{"memory:\n  history_max_bytes: 1500000\n", 1_500_000, 1_500_000},
		{"memory:\n  history_max_bytes: 300000\n  history_retain_bytes: 100000\n", 300_000, 100_000},
		{"memory:\n  history_max_bytes: 500000\n  history_retain_bytes: 200000\n", 500_000, 200_000},
		{"memory:\n  history_retain_bytes: 50000\n", 300_000, 50_000},
		{"memory:\n  history_max_bytes: 200000\n  history_retain_bytes: 250000\n", 200_000, 200_000},
		{"memory:\n  history_max_bytes: 200000\n  history_retain_bytes: 0\n", 200_000, 200_000},
		{"memory:\n  history_retain_bytes: -1\n", 300_000, 100_000},
	} {
		cfg := mustLoadFromYAML(t, tc.yaml, minimalEnv)
		if cfg.Memory.HistoryMaxBytes != tc.high || cfg.Memory.HistoryRetainBytes != tc.low {
			t.Errorf("%q: Memory = %+v、期待 %d / %d", tc.yaml, cfg.Memory, tc.high, tc.low)
		}
	}
}

func TestBuildConfigRTCIceAdvertiseIPsEnvOverridesYAML(t *testing.T) {
	env := map[string]string{"OPENAI_API_KEY": "openai", "RTC_ICE_ADVERTISE_IPS": " 192.168.0.100,100.64.0.1, ,192.168.0.101 "}
	cfg := mustLoadFromYAML(t, "rtc:\n  ice_advertise_ips: [10.0.0.1]\n", env)
	want := []string{"192.168.0.100", "100.64.0.1", "192.168.0.101"}
	if !reflect.DeepEqual(cfg.RTCIceAdvertiseIPs, want) {
		t.Fatalf("RTCIceAdvertiseIPs = %#v, want %#v", cfg.RTCIceAdvertiseIPs, want)
	}
}

func TestBuildConfigFallsBackOnOutOfRangeNumbers(t *testing.T) {
	cfg := mustLoadFromYAML(t, "conversation:\n  idle_timeout_seconds: -1\n", minimalEnv)
	if cfg.ConversationIdleTimeout != 30*time.Minute {
		t.Errorf("ConversationIdleTimeout = %s, want default", cfg.ConversationIdleTimeout)
	}
}

// config.sample.yamlがそのままでも、コメントアウトされた項目をすべて有効にしても読み込めることを確かめる。
// 構造体に無い項目がサンプルに書かれていると、未知のキーとしてエラーになる。
func TestConfigSampleYAMLIsLoadable(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "config.sample.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadFromYAML(t, string(data), minimalEnv); err != nil {
		t.Fatalf("config.sample.yaml: %v", err)
	}

	keyLine := regexp.MustCompile(`^( *)# ([a-z_]+:.*)$`)
	nestedLine := regexp.MustCompile(`^( *)#   (- .*|[a-z0-9_]+: .*)$`)
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if m := keyLine.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + m[2]
		} else if m := nestedLine.FindStringSubmatch(line); m != nil {
			lines[i] = m[1] + "  " + m[2]
		}
	}
	cfg, err := loadFromYAML(t, strings.Join(lines, "\n"), minimalEnv)
	if err != nil {
		t.Fatalf("config.sample.yaml（全項目有効）: %v", err)
	}
	if len(cfg.TTS.Providers) != 2 || len(cfg.RTCIceAdvertiseIPs) != 1 {
		t.Fatalf("コメントアウトされた項目が有効になっていません: %+v", cfg)
	}
}

func TestBuildConfigUsesDefaultSystemPrompt(t *testing.T) {
	cfg := mustLoadFromYAML(t, "", minimalEnv)
	if cfg.AdditionalSystemPrompt != "" || cfg.BrainSystemPrompt != defaultBrainPrompt {
		t.Fatal("既定のプロンプトが違います")
	}
}
func TestBuildConfigAppendsAdditionalSystemPrompt(t *testing.T) {
	cfg := mustLoadFromYAML(t, "additional_system_prompt: |\n  合成の指示です。\n", minimalEnv)
	if strings.TrimSpace(cfg.AdditionalSystemPrompt) != "合成の指示です。" || !strings.Contains(cfg.BrainSystemPrompt, "合成の指示です。") {
		t.Fatal("追加指示が適用されていません")
	}
}

func TestLegacyEnvWarnings(t *testing.T) {
	env := map[string]string{"TTS_PROVIDER": "voicevox", "ELEVENLABS_MODEL_ID": "eleven_v3", "WS_ADDR": " ", "OPENAI_API_KEY": "secret"}
	got := legacyEnvWarnings(func(name string) string { return env[name] })
	if len(got) != 2 || !strings.Contains(got[0], "ELEVENLABS_MODEL_ID") || !strings.Contains(got[0], "tts.providers") || !strings.Contains(got[1], "TTS_PROVIDER") {
		t.Fatalf("warnings = %#v", got)
	}
}

func TestPluginConfigs(t *testing.T) {
	cfg := mustLoadFromYAML(t, "plugins:\n  sample:\n    url: http://example.test\n    count: 2\n  other: {}\n", minimalEnv)
	if got := cfg.PluginConfigNames(); !reflect.DeepEqual(got, []string{"other", "sample"}) {
		t.Fatalf("PluginConfigNames = %v", got)
	}
	var sample struct {
		URL   string `yaml:"url"`
		Count int    `yaml:"count"`
	}
	if err := cfg.DecodePluginConfig("sample", &sample); err != nil {
		t.Fatal(err)
	}
	if sample.URL != "http://example.test" || sample.Count != 2 {
		t.Fatalf("sample = %+v", sample)
	}

	// 書かれていないプラグインは、値を変えずにエラーにしない。
	missing := struct {
		URL string `yaml:"url"`
	}{URL: "既定値"}
	if err := cfg.DecodePluginConfig("missing", &missing); err != nil || missing.URL != "既定値" {
		t.Fatalf("missing = %+v, err = %v", missing, err)
	}

	// プラグインの設定の中の未知のキーや型の誤りは、エラーにする。
	var wrong struct {
		URL string `yaml:"url"`
	}
	if err := cfg.DecodePluginConfig("sample", &wrong); err == nil {
		t.Fatal("未知のキーでエラーになりません")
	}
	var wrongType struct {
		URL   string `yaml:"url"`
		Count bool   `yaml:"count"`
	}
	if err := cfg.DecodePluginConfig("sample", &wrongType); err == nil {
		t.Fatal("型の誤りでエラーになりません")
	}
}

// 以前の tts.voicevox・tts.elevenlabs が残っていたら、移行し忘れに気づけるよう起動時にエラーにする。
func TestReadConfigFileRejectsLegacyTTSKeys(t *testing.T) {
	for _, content := range []string{
		"tts:\n  voicevox:\n    speaker_id: 1\n",
		"tts:\n  elevenlabs:\n    voice_id: voice\n",
	} {
		if _, err := loadFromYAML(t, content, minimalEnv); err == nil {
			t.Errorf("yaml=%q: 古いTTSの設定でエラーになりません", content)
		}
	}
}

func TestVoiceModelSettingsDefaultsAndOverrides(t *testing.T) {
	cfg := mustLoadFromYAML(t, "", minimalEnv)
	if got := cfg.Brain.VoiceModels["low"]; got.Model != "gpt-6-luna" || got.ReasoningEffort != "low" {
		t.Fatal(got)
	}
	if got := cfg.Brain.VoiceModels["medium"]; got.Model != "gpt-6-luna" || got.ReasoningEffort != "medium" {
		t.Fatal(got)
	}
	if got := cfg.Brain.VoiceModels["high"]; got.Model != cfg.Brain.Model || got.ReasoningEffort != cfg.Brain.ReasoningEffort {
		t.Fatal(got)
	}
	cfg = mustLoadFromYAML(t, `openai:
  brain:
    model: default
    reasoning_effort: high
    voice_models:
      low:
        model: custom-low
        reasoning_effort: none
      medium:
        reasoning_effort: low
      high:
        model: custom-high
`, minimalEnv)
	if got := cfg.Brain.VoiceModels["low"]; got.Model != "custom-low" || got.ReasoningEffort != "none" {
		t.Fatal(got)
	}
	if got := cfg.Brain.VoiceModels["medium"]; got.Model != "default" || got.ReasoningEffort != "low" {
		t.Fatal(got)
	}
	if got := cfg.Brain.VoiceModels["high"]; got.Model != "custom-high" || got.ReasoningEffort != "high" {
		t.Fatal(got)
	}
	if cfg.Brain.Model != "default" || cfg.Brain.ReasoningEffort != "high" {
		t.Fatal(cfg.Brain)
	}
}

func TestVoiceModelDefaultsRespectCustomBrainConfiguration(t *testing.T) {
	for _, yaml := range []string{
		"openai:\n  brain:\n    model: custom\n",
		"openai:\n  brain:\n    reasoning_effort: high\n",
		"openai:\n  brain:\n    endpoint: http://localhost:8080/responses\n",
	} {
		cfg := mustLoadFromYAML(t, yaml, minimalEnv)
		for tier, model := range cfg.Brain.VoiceModels {
			if model.Model != cfg.Brain.Model || model.ReasoningEffort != cfg.Brain.ReasoningEffort {
				t.Fatal(tier, model, cfg.Brain)
			}
		}
	}
}
