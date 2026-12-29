package main

import (
	"context"
	"fmt"
	"log"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/audioframe"
	"github.com/tetetratra/smart-speaker/internal/components/audiopace"
	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationclock"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/decision"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/realtime"
	"github.com/tetetratra/smart-speaker/internal/components/rtcout"
	"github.com/tetetratra/smart-speaker/internal/components/rtcpeer"
	"github.com/tetetratra/smart-speaker/internal/components/schedule"
	"github.com/tetetratra/smart-speaker/internal/components/speechsegment"
	"github.com/tetetratra/smart-speaker/internal/components/tts"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/events"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/globalstate"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/participants"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/features/screencapture"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/plugins/browser"
	"github.com/tetetratra/smart-speaker/internal/plugins/claudecode"
	mcpplugin "github.com/tetetratra/smart-speaker/internal/plugins/mcp"
	"github.com/tetetratra/smart-speaker/internal/plugins/playbackvolume"
	"github.com/tetetratra/smart-speaker/internal/plugins/shell"
	"github.com/tetetratra/smart-speaker/internal/plugins/switchbot"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/tools/registry"
	types "github.com/tetetratra/smart-speaker/internal/types"
)

func main() {
	log.SetFlags(0)

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	setLocalTimeZone()

	cfg := app.LoadConfig()
	memoryStore, err := memory.NewStore(cfg.Memory.StorePath)
	if err != nil {
		log.Fatalf("failed to init memory store: %v", err)
	}

	state, err := globalstate.NewStore(filepath.Join(filepath.Dir(cfg.Memory.StorePath), "global-state.json"))
	if err != nil {
		log.Fatal(err)
	}
	settings, err := globalsettings.NewStore(globalsettings.Paths{
		WakeMode: cfg.WakeModeStorePath,
		Theme:    cfg.ThemeStorePath,
		Volume:   filepath.Join(filepath.Dir(cfg.Memory.StorePath), "playback-volume.json"),
		TTS:      cfg.TTS.StorePath,
	})
	if err != nil {
		log.Fatalf("グローバル設定の読み込み: %v", err)
	}
	ttsSelector, err := tts.NewSelector(cfg.TTS, settings)
	if err != nil {
		log.Fatal(err)
	}
	historyStore, err := conversationhistory.NewStore(cfg.ConversationHistoryPath)
	if err != nil {
		log.Fatalf("failed to init conversation history: %v", err)
	}
	participantStore, err := participants.NewStore(cfg.ParticipantStorePath)
	if err != nil {
		log.Fatal(err)
	}
	usage, err := aiusage.Open(ctx, filepath.Join(filepath.Dir(cfg.Memory.StorePath), "ai-usage.jsonl"))
	if err != nil {
		log.Print("aiusage: 計測を開始できません")
	}
	phrases, phraseErr := decision.LoadPhrases(ctx, filepath.Join(filepath.Dir(cfg.Memory.StorePath), "decision-phrases.json"), cfg.AdditionalSystemPrompt, cfg.APIKey, "gpt-6-luna", cfg.Brain.Endpoint, usage)
	if phraseErr != nil {
		log.Printf("定型文の口調変換を読み込めないため既定の文を使います: %v", phraseErr)
	}
	services := runtimeServices{BrainActivity: &brain.ActivityStore{}, DecisionPhrases: phrases, Usage: usage, AppContext: ctx, TTS: ttsSelector, Settings: settings, GlobalState: state, History: historyStore, Participants: participantStore}
	services.HistoryCapacity = memory.NewHistoryCapacity(cfg.Memory.HistoryMaxBytes, cfg.Memory.HistoryRetainBytes, cfg.ConversationIdleTimeout > 0)
	// グラフの外からの入力（Claude Codeの通知・外部イベント・室温などの変化）は、gateway を通ってグラフへ入る。
	// サービスはグラフのコンポーネントより先に作るので、gateway だけ先に作って送り口を渡す。
	services.Gateway = gateway.New()
	services.Deliver = services.Gateway.Deliver
	services.Displays = display.NewStore()
	services.Plugins, err = buildPlugins(plugin.Deps{AppContext: ctx, Deliver: services.Deliver, Config: cfg.DecodePluginConfig, DataDir: filepath.Dir(cfg.Memory.StorePath)}, settings, services.Displays)
	if err != nil {
		log.Fatal(err)
	}
	if unknown := plugin.UnknownNames(services.Plugins, cfg.PluginConfigNames()); len(unknown) > 0 {
		log.Fatalf("config: config.yaml の plugins に、組み込まれていないプラグインの名前があります: %s", strings.Join(unknown, ", "))
	}
	services.Schedules, err = schedules.New(cfg.ScheduleStorePath, func(ctx context.Context, delivery schedules.Delivery) error {
		return services.Runner.Run(ctx, delivery.ID, delivery.ActionID, delivery.Event, delivery.Test)
	})
	if err != nil {
		log.Fatal(err)
	}
	sources := plugin.Sources(services.Plugins)
	sources[events.Source] = events.SourceDescription
	sources[events.ExternalSource] = events.ExternalSourceDescription
	services.Schedules.SetSources(sources)
	// スケジュールはグラフのコンポーネントで、実行結果は gateway を通さず記録係へ送る。
	// Runner はコンポーネントより先に作るので、コンポーネントだけ先に作って送り口を渡す。
	services.ScheduleStage = schedule.New(services.Schedules)
	services.WakeMode, err = wakemode.NewStore(settings, wakemode.DefaultSettings())
	if err != nil {
		log.Fatal(err)
	}
	services.ScreenCapture = screencapture.NewSessions(services.Displays)
	actionStore, err := actions.New(cfg.ActionStorePath)
	if err != nil {
		log.Fatal(err)
	}
	services.Actions = &actions.Runtime{Store: actionStore, Deliver: services.Deliver}
	services.Tools = buildToolRegistry(memoryStore, services)
	executor := execution.NewDynamic(services.Tools.Handlers)
	services.Runner = script.New(executor.Execute, services.ScheduleStage.Deliver).WithTitle(executor.Title).WithActions(services.Schedules.ResolveAction)
	server, chatStage, err := buildHTTPServer(cfg, memoryStore, services)
	if err != nil {
		log.Fatal(err)
	}
	defer closeHTTPServer(server)

	stages, err := buildStages(cfg, chatStage, memoryStore, services)
	if err != nil {
		log.Fatal(err)
	}
	defer closeStages(stages.all()...)

	g := graph.New()
	defer g.Close()

	wireGraph(g, stages)
	runHTTPServer(server)

	log.Printf("main ctx err: %v", ctx.Err())

	if err := g.Run(ctx); err != nil {
		log.Fatalf("graph run error: %v", err)
	}
}

func setLocalTimeZone() {
	loc, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		log.Printf("failed to load timezone: %v", err)
		return
	}
	time.Local = loc
}

func closeStages(stages ...*graph.Stage) {
	for _, st := range stages {
		if st != nil {
			st.Close()
		}
	}
}

type appStages struct {
	chat, rtcpeer, session, input, response, recorder, flow, brain, clock, segment, tts, frame, pace, output, gateway, schedule *graph.Stage
}

func (s appStages) all() []*graph.Stage {
	return []*graph.Stage{s.chat, s.rtcpeer, s.session, s.input, s.response, s.recorder, s.flow, s.brain, s.clock, s.segment, s.tts, s.frame, s.pace, s.output, s.gateway, s.schedule}
}

func buildStages(cfg app.Config, chatStage *graph.Stage, memoryStore *memory.Store, services runtimeServices) (appStages, error) {
	var stages appStages
	stages.chat = chatStage
	generationStore := generation.NewStore()
	pauseStore := playbackpause.NewStore()
	historyStore := services.History
	if historyStore == nil {
		var err error
		if historyStore, err = conversationhistory.NewStore(cfg.ConversationHistoryPath); err != nil {
			return appStages{}, err
		}
	}
	if memoryStore == nil {
		return appStages{}, fmt.Errorf("memory store is required")
	}
	memoryOperationCreator, err := memory.NewOpenAIClient(memory.OpenAIClientConfig{
		APIKey:    cfg.APIKey,
		Model:     cfg.Memory.Model,
		ImageURLs: historyStore.ImageURLs, Usage: services.Usage,
	})
	if err != nil {
		return appStages{}, fmt.Errorf("failed to init memory operation creator: %w", err)
	}
	gw := services.Gateway
	if gw == nil {
		gw = gateway.New()
	}
	services.Deliver = gw.Deliver
	memoryCreatorHook, err := memory.NewCreatorHook(memory.CreatorHookConfig{
		OperationCreator:   memoryOperationCreator,
		Memory:             memoryStore,
		Deliver:            gw.Deliver,
		MaxHistoryBytes:    cfg.Memory.HistoryMaxBytes,
		RetainHistoryBytes: cfg.Memory.HistoryRetainBytes,
		HistoryCapacity:    services.HistoryCapacity,
	})
	if err != nil {
		return appStages{}, fmt.Errorf("failed to init memory creator hook: %w", err)
	}

	toolRegistry := services.Tools
	if toolRegistry == nil {
		services.History = historyStore
		toolRegistry = buildToolRegistry(memoryStore, services)
	}
	// Realtime はツールを持たず会話だけで返事をするので、ツールの使い方を含むプラグインの指示は頭脳AIにだけ渡す。
	rt, err := realtime.NewStages(realtime.Config{
		WakeMode: services.WakeMode, Display: services.Displays, Usage: services.Usage,
		APIKey: cfg.APIKey, Model: cfg.RealtimeModel, Endpoint: cfg.RealtimeEndpoint,
		History: historyStore, Decision: decision.Client{APIKey: cfg.APIKey, Model: cfg.DecisionModel, Endpoint: cfg.DecisionEndpoint, Phrases: services.DecisionPhrases, Instructions: cfg.AdditionalSystemPrompt}, TranscriptionModel: cfg.TranscriptionModel,
		TurnDetection: cfg.RealtimeVAD, NoiseReduction: cfg.RealtimeNoiseReduction,
		Instructions: "ユーザーの日本語音声を文字起こししてください。", Generation: generationStore, Pause: pauseStore, QuietAfter: cfg.ConversationQuietAfter,
	})
	if err != nil {
		return appStages{}, err
	}
	stages.session, stages.input, stages.response = rt.Session, rt.Input, rt.Response
	stages.brain, err = brain.NewStage(brain.Config{Activity: services.BrainActivity, Usage: services.Usage, APIKey: cfg.APIKey, Endpoint: cfg.Brain.Endpoint,
		Model: cfg.Brain.Model, ReasoningEffort: cfg.Brain.ReasoningEffort, VoiceModels: cfg.Brain.VoiceModels,
		Instructions: plugin.Instructions(cfg.BrainSystemPrompt, services.Plugins),
		Recipients: func() []string {
			if services.Participants == nil {
				return nil
			}
			return services.Participants.Names()
		},
		Tools: toolRegistry.Definitions, Executor: execution.NewDynamic(toolRegistry.AIHandlers),
		History: historyStore, Memory: memoryStore, Generation: generationStore, HistoryCheckpointPath: cfg.Brain.HistoryCheckpointPath,
	})
	if err != nil {
		return appStages{}, err
	}
	stages.flow, err = conversationflow.NewStage(conversationflow.Config{Usage: services.Usage, Generation: generationStore, Pause: pauseStore, Display: services.Displays})
	if err != nil {
		return appStages{}, err
	}
	stages.gateway = gw.Stage()
	if services.ScheduleStage != nil {
		stages.schedule = services.ScheduleStage.Stage()
	}
	stages.recorder = conversationrecorder.NewStage(conversationrecorder.Config{History: historyStore, Usage: services.Usage})
	// 会話の時計は、最後に相手に向けた合図があってから一定時間たったら、それぞれの処理を呼ぶ。
	quietActions := []conversationclock.QuietAction{rt.Talk}
	if services.WakeMode != nil {
		quietActions = append(quietActions, wakemode.DozeAction{Store: services.WakeMode})
	}
	// idle_timeout_seconds が0ならメモリ化しない。
	if cfg.ConversationIdleTimeout > 0 {
		quietActions = append(quietActions, memory.IdleAction{Hook: memoryCreatorHook, History: historyStore, Wait: cfg.ConversationIdleTimeout})
	}
	if services.Usage != nil {
		quietActions = append(quietActions, services.Usage)
	}
	stages.clock = conversationclock.NewStage(conversationclock.Config{Actions: quietActions, OnActive: services.Usage.Activate})

	stages.tts, err = tts.NewStage(services.TTS)
	if err != nil {
		return appStages{}, err
	}
	stages.segment = speechsegment.NewStage()
	stages.frame = audioframe.NewStage()
	stages.pace = audiopace.NewStage()
	stages.output, err = rtcout.NewStage(rtcout.Config{Display: services.Displays})
	if err != nil {
		return appStages{}, err
	}
	// ユーザーが話し始めたら、送出の直前で読み上げを止める。止めている間に世代が進んだ音声を捨てられるよう、世代のフィルタより先に付ける。
	playbackpause.AttachHold(stages.pace, pauseStore)
	for _, stage := range []*graph.Stage{stages.segment, stages.tts, stages.frame, stages.pace, stages.chat, stages.output} {
		if stage != nil {
			generation.AttachFilter(stage, generationStore)
		}
	}
	stages.rtcpeer, err = rtcpeer.NewStage(rtcpeer.Config{IceAdvertiseIPs: cfg.RTCIceAdvertiseIPs})
	if err != nil {
		closeStages(stages.all()...)
		return appStages{}, err
	}
	return stages, nil
}

func buildToolRegistry(memoryStore *memory.Store, services runtimeServices) *registry.Registry {
	plugins := services.Plugins
	reg := registry.New(registry.Config{AppContext: services.AppContext,
		WakeMode:      services.WakeMode,
		TTS:           services.TTS,
		Settings:      services.Settings,
		GlobalState:   services.GlobalState,
		ScreenCapture: services.ScreenCapture,
		Displays:      services.Displays,
		Schedules:     services.Schedules,
		Memory:        memoryStore,
		History:       services.History,
		Actions:       services.Actions,
		Deliver:       services.Deliver,
		// MCP の認可の直後に増えたツールも使えるよう、プラグインのツールは呼ぶたびに集め直す。
		PluginTools: func() []tools.Handler { return plugin.Tools(plugins) },
	})
	if services.Actions != nil {
		services.Actions.Names = reg.Names
		services.Actions.Builtins = reg.Builtins
		services.Actions.Store.Builtins = reg.BuiltinNames
		exec := execution.NewDynamic(reg.Handlers)
		services.Actions.Execute, services.Actions.Title = exec.Execute, exec.Title
		if services.Schedules != nil {
			services.Schedules.SetActions(services.Actions.List)
		}
	}
	return reg
}

func wireGraph(g *graph.Graph, s appStages) {
	add := func(st *graph.Stage) *graph.Node {
		if st == nil {
			return nil
		}
		return g.AddNode(st)
	}
	chat, peer := add(s.chat), add(s.rtcpeer)
	// session・input・response は、Realtime API の1本の会話セッションを共有する3つのコンポーネント。
	session, input, response := add(s.session), add(s.input), add(s.response)
	recorder, flow, brainNode := add(s.recorder), add(s.flow), add(s.brain)
	// 会話の記録は、すべて記録係（recorder）が保存してから会話の流れ（flow）へ渡す。
	connect(g, flow, recorder, types.EventConversationInput{})
	connect(g, session, recorder, types.EventConversationInput{})
	connect(g, response, recorder, types.EventConversationInput{})
	connect(g, brainNode, recorder, types.EventConversationInput{})
	connect(g, brainNode, flow, types.EventBrainDecision{})
	connect(g, recorder, flow, types.EventConversationInput{})
	connect(g, recorder, response, types.EventConversationInput{})
	// 会話の時計は、返答したり頭脳AIに任せたりした発話と、タップなどでの半覚醒、リマインダーからの話しかけで進む。
	clock := add(s.clock)
	connect(g, flow, clock, types.EventConversationActive{})
	connect(g, input, clock, types.EventConversationActive{})
	connect(g, flow, brainNode, types.EventBrainRequest{})
	connect(g, flow, response, types.EventVoiceTurnSettled{}, types.EventResponseRequest{}, types.EventGenerationChanged{})
	// 割り込みと判定して世代を進めたら、画面にも読み上げの停止を知らせる。
	connect(g, flow, chat, types.EventGenerationChanged{})
	connect(g, input, flow, types.EventSpeechStart{}, types.EventVoiceDecision{})
	connect(g, input, chat, types.EventVoiceDecision{})
	connect(g, response, chat, types.EventPlaybackMarker{})
	connect(g, chat, flow, types.EventPlaybackAcknowledged{})
	connect(g, peer, flow, types.EventRTCPeerOutputSink{})
	gw := add(s.gateway)
	connect(g, gw, flow, types.EventConversationDelivery{})
	schedule := add(s.schedule)
	connect(g, flow, schedule, types.EventScheduleTrigger{})
	connect(g, schedule, recorder, types.EventConversationInput{})
	connect(g, recorder, chat, types.EventConversationRecordAdded{})
	output := add(s.output)
	connect(g, peer, output, types.EventRTCPeerOutputSink{})
	segment, ttsNode, frame, pace := add(s.segment), add(s.tts), add(s.frame), add(s.pace)
	connect(g, chat, peer, types.EventRTCSignal{})
	connect(g, peer, chat, types.EventRTCSignal{})
	connect(g, peer, input, types.EventRTCPeerAudioFrame{})
	connect(g, peer, session, types.EventRTCPeerOutputSink{})
	connect(g, response, segment, types.EventResponseText{})
	connect(g, segment, ttsNode, types.EventTimelineItem{}, types.EventAgentTimelineEnd{})
	connect(g, ttsNode, frame, types.EventPlayableSpeech{}, types.EventAgentTimelineEnd{})
	connect(g, frame, pace, types.EventAudioFrame{})
	connect(g, pace, output, types.EventAudioFrame{})
	connect(g, output, chat, types.EventAudioSent{})
	connect(g, output, response, types.EventAudioSent{})
	connect(g, input, chat, types.EventGenerationChanged{}, types.EventSpeechStart{}, types.EventSpeechEnd{})
	connect(g, session, chat, types.EventRealtimeStatus{}, types.EventVADWaiting{})
}

// buildPlugins は本体に組み込むプラグインを作る。並び順はツールの並び順になる。
func buildPlugins(deps plugin.Deps, settings *globalsettings.Store, displays ...*display.Store) ([]plugin.Plugin, error) {
	switchBot, err := switchbot.New(deps)
	if err != nil {
		return nil, err
	}
	claudeCode, err := claudecode.New(deps)
	if err != nil {
		return nil, err
	}
	mcp, err := mcpplugin.New(deps)
	if err != nil {
		return nil, err
	}
	shellPlugin, err := shell.New(deps)
	if err != nil {
		return nil, err
	}
	playbackVolume := playbackvolume.New(deps, settings)
	return []plugin.Plugin{
		browser.New(displays...),
		playbackVolume,
		switchBot,
		claudeCode,
		claudeCode.Codex(),
		mcp,
		shellPlugin,
	}, nil
}

// connect は from から to へ、events と同じ型のイベントだけを流す。events にはゼロ値を渡す。
func connect(g *graph.Graph, from, to *graph.Node, events ...types.Event) {
	if from == nil || to == nil {
		return
	}
	g.Connect(from, to, events...)
}
