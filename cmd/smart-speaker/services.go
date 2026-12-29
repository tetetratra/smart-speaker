package main

import (
	"context"

	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/decision"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/schedule"
	"github.com/tetetratra/smart-speaker/internal/components/tts"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/globalstate"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/participants"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/features/screencapture"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
	"github.com/tetetratra/smart-speaker/internal/tools/registry"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// runtimeServices はHTTP APIと会話処理で共有する状態をまとめる。
type runtimeServices struct {
	Usage           *aiusage.Store
	DecisionPhrases *decision.PhraseStore
	BrainActivity   *brain.ActivityStore
	// Plugins は本体に組み込むプラグイン。ツール・HTTP・指示文・購読できる記録をここから集める。
	Plugins    []plugin.Plugin
	AppContext context.Context
	Runner     *script.Runner
	// Tools はツールの定義とハンドラ。MCP の認可の直後などに増えるツールも、呼ぶたびに取り直して返す。nil なら buildStages で作る。
	Tools    *registry.Registry
	WakeMode *wakemode.Store
	// Settings は全端末共通のユーザー設定の正本。
	Settings      *globalsettings.Store
	GlobalState   *globalstate.Store
	ScreenCapture *screencapture.Sessions
	// Displays は接続中の端末と、会話の音声を受け持つ端末。nil なら全端末で音声をやりとりする。
	Displays  *display.Store
	Schedules *schedules.Service
	Actions   *actions.Runtime
	// ScheduleStage はスケジュールのコンポーネント。nil ならグラフに載せない。
	ScheduleStage *schedule.Stage
	// Gateway はグラフの外とグラフの境目。nil なら buildStages で作る。
	Gateway *gateway.Gateway
	// Deliver は Gateway を通して会話へ1件届ける。Claude Codeの通知・外部イベントなどが使う。
	Deliver func(context.Context, types.ConversationInput) error
	TTS     *tts.Selector
	// History は会話履歴。記録係（conversationrecorder）が記録し、realtime-response・振り分け・頭脳AI・画面連携が直接読む。nil なら buildStages で作る。
	History         *conversationhistory.Store
	Participants    *participants.Store
	HistoryCapacity *memory.HistoryCapacity
}
