package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/tts"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// Config holds runtime settings.
type Config struct {
	WakeModeStorePath                                   string
	ThemeStorePath                                      string
	WhiteboardStorePath                                 string
	WidgetStorePath                                     string
	APIKey                                              string
	ScheduleStorePath                                   string
	ActionStorePath                                     string
	ConversationHistoryPath                             string
	ParticipantStorePath                                string
	RealtimeModel                                       string
	DecisionModel, DecisionEndpoint, TranscriptionModel string
	RealtimeVAD                                         string
	RealtimeNoiseReduction                              string
	RealtimeEndpoint                                    string
	Brain                                               BrainConfig
	Memory                                              MemoryConfig
	// AdditionalSystemPrompt は判断AIの振り分けと定型文の口調変換で使用する。
	AdditionalSystemPrompt  string
	BrainSystemPrompt       string
	ConversationIdleTimeout time.Duration
	// ConversationQuietAfter は、前に相手にした発話からこれだけ空いたら、短い独り言を無視しやすくする長さ。
	ConversationQuietAfter time.Duration
	TTS                    tts.Config
	RTCIceAdvertiseIPs     []string
	WSAddr                 string
	WebDistDir             string
	// pluginConfigs は config.yaml の plugins の下の、プラグインの名前ごとの設定。中身はプラグインが読む。
	pluginConfigs map[string]yaml.Node
}

// BrainConfig は頭脳AIの設定。
type BrainConfig struct {
	Model string
	// ReasoningEffort は Responses API の reasoning.effort。
	ReasoningEffort string
	// Endpoint はテスト用の Responses API の接続先。空なら OpenAI の公式エンドポイント。
	Endpoint string
	// HistoryCheckpointPath は前回の履歴キャッシュの境目を保存する内部パス。
	HistoryCheckpointPath string
	VoiceModels           map[types.BrainTier]brain.ModelSettings
}

// DecodePluginConfig は、config.yaml の plugins.<name> の中身を v に読み込む。
// 書かれていなければ v を変えずに nil を返す。書き間違いに気づけるよう、未知のキーや型の誤りはエラーにする。
func (c Config) DecodePluginConfig(name string, v any) error {
	node, ok := c.pluginConfigs[name]
	if !ok {
		return nil
	}
	data, err := yaml.Marshal(&node)
	if err != nil {
		return fmt.Errorf("config: plugins.%s: %w", name, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("config: plugins.%s: %w", name, err)
	}
	return nil
}

// PluginConfigNames は、config.yaml の plugins の下に書かれた名前を名前順に返す。
func (c Config) PluginConfigNames() []string {
	names := make([]string, 0, len(c.pluginConfigs))
	for name := range c.pluginConfigs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

type MemoryConfig struct {
	Model     string
	StorePath string
	// HistoryMaxBytes は、古い会話から長期メモリにし始める履歴の大きさ。
	HistoryMaxBytes int
	// HistoryRetainBytes は、メモリ化したあとに残す履歴の大きさの上限。
	HistoryRetainBytes int
}

// DefaultConfigPathは設定ファイルの既定の場所。作業ディレクトリからの相対パス。
const DefaultConfigPath = "config.yaml"

// ConfigPathEnvは設定ファイルの場所を変えるための環境変数。検証用の設定を読ませるときなどに使う。
const ConfigPathEnv = "SMART_SPEAKER_CONFIG"

// legacyEnvVarsは、config.yamlへ移したため読まなくなった環境変数と、移行先の項目。
// 設定したまま移行を忘れると既定値で動いてしまうため、起動時に警告する。
var legacyEnvVars = map[string]string{
	"OPENAI_REALTIME_MODEL":             "openai.realtime.model",
	"OPENAI_REALTIME_VAD":               "openai.realtime.vad",
	"OPENAI_REALTIME_ENDPOINT":          "openai.realtime.endpoint",
	"OPENAI_MEMORY_MODEL":               "memory.model",
	"MEMORY_STORE_PATH":                 "memory.store_path",
	"SCHEDULES_STORE_PATH":              "schedules.store_path",
	"CONVERSATION_IDLE_TIMEOUT_SECONDS": "conversation.idle_timeout_seconds",
	"TTS_PROVIDER":                      "tts.provider",
	"VOICEVOX_ENDPOINT":                 "tts.providers",
	"VOICEVOX_SPEAKER_ID":               "tts.providers",
	"VOICEVOX_SPEED_SCALE":              "tts.providers",
	"ELEVENLABS_VOICE_ID":               "tts.providers",
	"ELEVENLABS_MODEL_ID":               "tts.providers",
	"WAKE_MODE_STORE_PATH":              "wake.store_path",
	"WS_ADDR":                           "server.ws_addr",
	"WEB_DIST_DIR":                      "server.web_dist_dir",
}

// LoadConfigはシークレットを環境変数から、それ以外の設定値をconfig.yamlから読み込む。
// config.yamlが無い場合や項目が書かれていない場合は、アプリケーション側の既定値を使う。
func LoadConfig() Config {
	path := DefaultConfigPath
	if p := strings.TrimSpace(os.Getenv(ConfigPathEnv)); p != "" {
		path = p
	}
	file, err := readConfigFile(path)
	if err != nil {
		log.Fatal(err)
	}
	for _, warning := range legacyEnvWarnings(os.Getenv) {
		log.Print(warning)
	}
	cfg, err := buildConfig(file, os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	return cfg
}

// legacyEnvWarningsは、設定されている旧環境変数ごとの警告文を名前順に返す。
func legacyEnvWarnings(getenv func(string) string) []string {
	names := make([]string, 0, len(legacyEnvVars))
	for name := range legacyEnvVars {
		if strings.TrimSpace(getenv(name)) != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	warnings := make([]string, 0, len(names))
	for _, name := range names {
		warnings = append(warnings, fmt.Sprintf("config: warning: %s is no longer read; set %s in config.yaml instead", name, legacyEnvVars[name]))
	}
	return warnings
}

// configFileはconfig.yamlの構造。項目の説明はconfig.sample.yamlに書く。
// 0や空文字を有効な値として扱う項目は、未指定と区別するためにポインタにする。
type configFile struct {
	AdditionalSystemPrompt string `yaml:"additional_system_prompt"`
	Server                 struct {
		WSAddr     string `yaml:"ws_addr"`
		WebDistDir string `yaml:"web_dist_dir"`
	} `yaml:"server"`
	RTC struct {
		ICEAdvertiseIPs []string `yaml:"ice_advertise_ips"`
	} `yaml:"rtc"`
	OpenAI struct {
		Decisions struct {
			Model    string `yaml:"model"`
			Endpoint string `yaml:"endpoint"`
		} `yaml:"decisions"`
		Realtime struct {
			TranscriptionModel string `yaml:"transcription_model"`
			Model              string `yaml:"model"`
			VAD                string `yaml:"vad"`
			NoiseReduction     string `yaml:"noise_reduction"`
			Endpoint           string `yaml:"endpoint"`
		} `yaml:"realtime"`
		Brain struct {
			Model           string `yaml:"model"`
			ReasoningEffort string `yaml:"reasoning_effort"`
			Endpoint        string `yaml:"endpoint"`
			VoiceModels     struct {
				Low    brain.ModelSettings `yaml:"low"`
				Medium brain.ModelSettings `yaml:"medium"`
				High   brain.ModelSettings `yaml:"high"`
			} `yaml:"voice_models"`
		} `yaml:"brain"`
	} `yaml:"openai"`
	Conversation struct {
		IdleTimeoutSeconds *int `yaml:"idle_timeout_seconds"`
		QuietAfterSeconds  *int `yaml:"quiet_after_seconds"`
	} `yaml:"conversation"`
	Memory struct {
		Model              string `yaml:"model"`
		StorePath          string `yaml:"store_path"`
		HistoryMaxBytes    *int   `yaml:"history_max_bytes"`
		HistoryRetainBytes *int   `yaml:"history_retain_bytes"`
	} `yaml:"memory"`
	Actions struct {
		StorePath string `yaml:"store_path"`
	} `yaml:"actions"`
	Schedules struct {
		StorePath string `yaml:"store_path"`
	} `yaml:"schedules"`
	TTS struct {
		Providers []struct {
			ID     string `yaml:"id"`
			Label  string `yaml:"label"`
			URL    string `yaml:"url"`
			Credit string `yaml:"credit"`
		} `yaml:"providers"`
	} `yaml:"tts"`
	Wake struct {
		StorePath string `yaml:"store_path"`
	} `yaml:"wake"`
	// Plugins はプラグインの名前ごとの設定。中身はプラグインが自分で読む（Config.DecodePluginConfig）。
	Plugins map[string]yaml.Node `yaml:"plugins"`
}

// readConfigFileは設定ファイルを読む。ファイルが無い場合は全項目を既定値にする。
// 書き間違いに気づけるよう、未知のキーや型の誤りはエラーにする。
func readConfigFile(path string) (configFile, error) {
	var file configFile
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		log.Printf("config: %s not found; using default settings", path)
		return file, nil
	}
	if err != nil {
		return file, fmt.Errorf("failed to read %s: %w", path, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&file); err != nil && !errors.Is(err, io.EOF) {
		return file, fmt.Errorf("failed to parse %s: %w", path, err)
	}
	return file, nil
}

// buildConfigは設定ファイルの値と環境変数のシークレットから、既定値を補ったConfigを作る。
func buildConfig(file configFile, getenv func(string) string) (Config, error) {
	env := func(name string) string { return strings.TrimSpace(getenv(name)) }

	apiKey := env("OPENAI_API_KEY")
	if apiKey == "" {
		return Config{}, errors.New("OPENAI_API_KEY is not set")
	}

	// Responsesは履歴の要約・検索用に使用する。
	memoryCfg := MemoryConfig{
		// 長期メモリの抽出は、古くなった記憶の削除で日付を比べる。gpt-5.4-nano では判断が安定しなかったため、別の既定値にする。
		Model:              stringOr(file.Memory.Model, "gpt-6.2-sol"),
		StorePath:          stringOr(file.Memory.StorePath, "data/memories.json"),
		HistoryMaxBytes:    memory.DefaultMaxHistoryBytes,
		HistoryRetainBytes: memory.DefaultRetainHistoryBytes,
	}
	if limit := intOr(file.Memory.HistoryMaxBytes, 0); limit > 0 {
		// 明示した設定では、開始と退避後に同じ上限を使う従来の動作を保つ。
		memoryCfg.HistoryMaxBytes = limit
		memoryCfg.HistoryRetainBytes = limit
	}
	if retain := intOr(file.Memory.HistoryRetainBytes, 0); retain > 0 {
		memoryCfg.HistoryRetainBytes = min(retain, memoryCfg.HistoryMaxBytes)
	}
	dataDir := filepath.Dir(memoryCfg.StorePath)

	ttsCfg := tts.Config{StorePath: filepath.Join(dataDir, "tts.json")}
	for _, p := range file.TTS.Providers {
		ttsCfg.Providers = append(ttsCfg.Providers, tts.ProviderConfig{ID: p.ID, Label: p.Label, URL: p.URL, Credit: p.Credit})
	}

	// デプロイスクリプトが本番サーバーのIPを取得して渡すため、環境変数があればそちらを優先する。
	iceIPs := trimStrings(file.RTC.ICEAdvertiseIPs)
	if raw := env("RTC_ICE_ADVERTISE_IPS"); raw != "" {
		iceIPs = splitComma(raw)
	}

	idleTimeout := conversationIdleTimeout(file.Conversation.IdleTimeoutSeconds)
	defaultModel := stringOr(file.OpenAI.Brain.Model, "gpt-6.1-terra")
	defaultEffort := stringOr(file.OpenAI.Brain.ReasoningEffort, "low")
	voice := file.OpenAI.Brain.VoiceModels
	endpoint := strings.TrimSpace(file.OpenAI.Brain.Endpoint)
	low := brain.ModelSettings{Model: "gpt-6-luna", ReasoningEffort: "low"}
	medium := brain.ModelSettings{Model: "gpt-6-luna", ReasoningEffort: "medium"}
	high := brain.ModelSettings{Model: defaultModel, ReasoningEffort: defaultEffort}
	// 独自の頭脳AI設定を選んでいる環境で、未設定の音声振り分けが別のモデルに変わらないようにする。
	if defaultModel != "gpt-6.1-terra" || defaultEffort != "low" || endpoint != "" && !aiusage.StandardEndpoint(endpoint) {
		low, medium = high, high
	}
	voiceModels := map[types.BrainTier]brain.ModelSettings{
		types.BrainTierLow:    {Model: stringOr(voice.Low.Model, low.Model), ReasoningEffort: stringOr(voice.Low.ReasoningEffort, low.ReasoningEffort)},
		types.BrainTierMedium: {Model: stringOr(voice.Medium.Model, medium.Model), ReasoningEffort: stringOr(voice.Medium.ReasoningEffort, medium.ReasoningEffort)},
		types.BrainTierHigh:   {Model: stringOr(voice.High.Model, high.Model), ReasoningEffort: stringOr(voice.High.ReasoningEffort, high.ReasoningEffort)},
	}

	return Config{
		APIKey:                 apiKey,
		AdditionalSystemPrompt: file.AdditionalSystemPrompt,
		BrainSystemPrompt:      joinPrompts(defaultBrainPrompt, file.AdditionalSystemPrompt),
		DecisionModel:          stringOr(file.OpenAI.Decisions.Model, "gpt-6-luna"), DecisionEndpoint: strings.TrimSpace(file.OpenAI.Decisions.Endpoint), TranscriptionModel: stringOr(file.OpenAI.Realtime.TranscriptionModel, "gpt-transcribe"),
		RealtimeModel:          stringOr(file.OpenAI.Realtime.Model, "gpt-realtime-2.1"),
		RealtimeVAD:            stringOr(file.OpenAI.Realtime.VAD, "semantic_vad"),
		RealtimeNoiseReduction: stringOr(file.OpenAI.Realtime.NoiseReduction, "far_field"),
		RealtimeEndpoint:       strings.TrimSpace(file.OpenAI.Realtime.Endpoint),
		Brain: BrainConfig{
			Endpoint:              strings.TrimSpace(file.OpenAI.Brain.Endpoint),
			Model:                 defaultModel,
			ReasoningEffort:       defaultEffort,
			VoiceModels:           voiceModels,
			HistoryCheckpointPath: filepath.Join(dataDir, "brain-history-prefix.json"),
		},
		WakeModeStorePath:       stringOr(file.Wake.StorePath, filepath.Join(dataDir, "wake-mode.json")),
		ThemeStorePath:          filepath.Join(dataDir, "theme.json"),
		WhiteboardStorePath:     filepath.Join(dataDir, "whiteboard.json"),
		WidgetStorePath:         filepath.Join(dataDir, "widget.json"),
		ScheduleStorePath:       stringOr(file.Schedules.StorePath, filepath.Join(dataDir, "schedules.json")),
		ActionStorePath:         stringOr(file.Actions.StorePath, filepath.Join(dataDir, "actions.json")),
		ConversationHistoryPath: filepath.Join(dataDir, "conversation-history.json"),
		ParticipantStorePath:    filepath.Join(dataDir, "participants.json"),
		Memory:                  memoryCfg,
		ConversationIdleTimeout: idleTimeout,
		ConversationQuietAfter:  conversationQuietAfter(file.Conversation.QuietAfterSeconds),
		TTS:                     ttsCfg,
		RTCIceAdvertiseIPs:      iceIPs,
		WSAddr:                  stringOr(file.Server.WSAddr, ":8081"),
		WebDistDir:              stringOr(file.Server.WebDistDir, "web/dist"),
		pluginConfigs:           file.Plugins,
	}, nil
}

func stringOr(value, defaultValue string) string {
	if trimmed := strings.TrimSpace(value); trimmed != "" {
		return trimmed
	}
	return defaultValue
}

func intOr(value *int, defaultValue int) int {
	if value == nil {
		return defaultValue
	}
	return *value
}

// conversationIdleTimeoutは古い会話履歴を長期メモリ化するまでの無操作時間を返す。0は無効、負の値は既定値にする。
func conversationIdleTimeout(seconds *int) time.Duration {
	const defaultConversationIdleTimeout = 30 * time.Minute
	if seconds == nil || *seconds < 0 {
		return defaultConversationIdleTimeout
	}
	return time.Duration(*seconds) * time.Second
}

// conversationQuietAfterは、短い独り言を無視しやすくする、前の会話からの間隔を返す。0以下は既定値にする。
func conversationQuietAfter(seconds *int) time.Duration {
	const defaultConversationQuietAfter = 5 * time.Minute
	if seconds == nil || *seconds <= 0 {
		return defaultConversationQuietAfter
	}
	return time.Duration(*seconds) * time.Second
}

func trimStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func splitComma(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}

func joinPrompts(mainPrompt, localPrompt string) string {
	if strings.TrimSpace(mainPrompt) == "" {
		return localPrompt
	}
	if strings.TrimSpace(localPrompt) == "" {
		return mainPrompt
	}
	mainPrompt = strings.TrimRight(mainPrompt, "\n")
	localPrompt = strings.TrimLeft(localPrompt, "\n")
	return mainPrompt + "\n\n" + localPrompt
}
