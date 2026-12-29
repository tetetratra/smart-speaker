package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/tetetratra/smart-speaker/internal/components/tts"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/conversation"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/events"
	"github.com/tetetratra/smart-speaker/internal/features/globalstate"
	"github.com/tetetratra/smart-speaker/internal/features/historyimage"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/progressspeech"
	"github.com/tetetratra/smart-speaker/internal/features/reminders"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/screencapture"
	"github.com/tetetratra/smart-speaker/internal/features/theme"
	"github.com/tetetratra/smart-speaker/internal/features/ttsselection"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/features/whiteboard"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/states/globalsettings"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// Registry はツール定義とハンドラをまとめて管理します。
// プラグインのツールは呼ぶたびに取り直すので、MCP の認可の直後に増えたツールもすぐ頭脳AIと実行器に渡ります。
type Registry struct {
	entries     []entry
	pluginTools func() []tools.Handler
	actions     *actions.Runtime
}

type entry struct {
	def     map[string]any
	handler tools.Handler
}

// Config はツールの生成に必要な設定を持ちます。
type Config struct {
	AppContext    context.Context
	Actions       *actions.Runtime
	WakeMode      *wakemode.Store
	Settings      *globalsettings.Store
	ScreenCapture *screencapture.Sessions
	Displays      *display.Store
	Schedules     *schedules.Service
	Memory        *memory.Store
	GlobalState   *globalstate.Store
	History       *conversationhistory.Store
	TTS           *tts.Selector
	Deliver       func(context.Context, types.ConversationInput) error
	// PluginTools は、いま使えるプラグインのツールを返す。Definitions と Handlers のたびに呼ぶ。
	// tools.DefinitionProvider を実装しないものは登録しない。
	PluginTools func() []tools.Handler
}

// New は利用可能なツールをまとめて登録します。
func New(cfg Config) *Registry {
	var entries []entry

	var toolEntries []entry
	for _, feature := range []display.Feature{display.Screen, display.Camera} {
		capture := screencapture.Tool{Sessions: cfg.ScreenCapture, Feature: feature}
		toolEntries = append(toolEntries, entry{def: capture.Definition(), handler: capture})
	}
	for _, target := range []whiteboard.Target{whiteboard.WhiteboardTarget, whiteboard.WidgetTarget} {
		tool := &whiteboard.Tool{Target: target}
		toolEntries = append(toolEntries, entry{def: tool.Definition(), handler: tool})
	}
	progressSpeech := progressspeech.Tool{}
	toolEntries = append(toolEntries, entry{def: progressSpeech.Definition(), handler: progressSpeech})
	if cfg.History != nil {
		t := &conversation.QueryTool{History: cfg.History}
		toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
	}
	if cfg.History != nil && cfg.Deliver != nil {
		t := historyimage.Tool{History: cfg.History, Deliver: cfg.Deliver}
		toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
	}
	if cfg.TTS != nil {
		for _, readOnly := range []bool{true, false} {
			t := &ttsselection.Tool{Selector: cfg.TTS, ReadOnly: readOnly}
			toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
		}
	}
	if cfg.WakeMode != nil {
		for _, readOnly := range []bool{true, false} {
			t := &wakemode.Tool{Store: cfg.WakeMode, ReadOnly: readOnly}
			toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
		}
	}
	if cfg.Deliver != nil {
		reminder := &reminders.Tool{Deliver: cfg.Deliver}
		toolEntries = append(toolEntries, entry{def: reminder.Definition(), handler: reminder})
		t := &events.Tool{Deliver: cfg.Deliver}
		toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
	}
	if cfg.Settings != nil {
		t := &theme.Tool{Store: cfg.Settings}
		toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
	}
	if cfg.Displays != nil {
		for _, readOnly := range []bool{true, false} {
			t := &display.Tool{Store: cfg.Displays, ReadOnly: readOnly}
			toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
			for _, feature := range []display.Feature{display.Camera, display.Screen} {
				capture := &display.CaptureDeviceTool{Store: cfg.Displays, Feature: feature, ReadOnly: readOnly}
				toolEntries = append(toolEntries, entry{def: capture.Definition(), handler: capture})
			}
		}
	}
	if cfg.Schedules != nil {
		for _, operation := range []string{"register_schedule", "list_schedules", "show_schedule", "update_schedule", "delete_schedule", "test_schedule"} {
			t := &schedules.Tool{Service: cfg.Schedules, Operation: operation}
			toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
		}
	}
	if cfg.Memory != nil {
		for _, operation := range memory.Operations {
			t := &memory.Tool{Store: cfg.Memory, Operation: operation}
			toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
		}
	}

	if cfg.GlobalState != nil {
		for _, operation := range globalstate.Operations {
			t := &globalstate.Tool{Store: cfg.GlobalState, Operation: operation}
			toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
		}
	}
	if cfg.Actions != nil {
		for _, name := range actions.Operations {
			t := &actions.Tool{Runtime: cfg.Actions, Operation: name}
			toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
		}
	}
	for _, e := range toolEntries {
		entries = append(entries, e)
	}

	return &Registry{entries: entries, pluginTools: cfg.PluginTools, actions: cfg.Actions}
}

// all は、組み込みのツールのあとに、いま使えるプラグインのツールを並べて返す。
func (r *Registry) builtinEntries() []entry {
	if r.pluginTools == nil {
		return r.entries
	}
	entries := append([]entry{}, r.entries...)
	for _, t := range r.pluginTools() {
		if dp, ok := t.(tools.DefinitionProvider); ok {
			entries = append(entries, entry{def: dp.Definition(), handler: t})
		}
	}
	return entries
}

func (r *Registry) all() []entry {
	entries := append([]entry(nil), r.builtinEntries()...)
	if r.actions != nil {
		for _, t := range r.actions.Handlers() {
			entries = append(entries, entry{def: t.(tools.DefinitionProvider).Definition(), handler: t})
		}
	}
	return entries
}
func (r *Registry) Names() []string {
	names := make([]string, 0)
	for name := range r.Handlers() {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
func (r *Registry) Builtins() []actions.Action {
	entries := r.builtinEntries()
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.handler.Name()]++
	}
	seen := map[string]bool{}
	list := make([]actions.Action, 0)
	for _, e := range entries {
		name := e.handler.Name()
		if seen[name] {
			continue
		}
		seen[name] = true
		raw, _ := json.Marshal(e.def["parameters"])
		description, _ := e.def["description"].(string)
		tags, _ := e.def["tags"].([]string)
		callable := counts[name] == 1
		if !callable {
			description = "名前が重複しているため実行できません。MCPのallowed_toolsやサーバー名を変更して重複を解消してください。"
		}
		list = append(list, actions.Action{ID: "builtin:" + name, Kind: "builtin", Spec: actions.Spec{Name: name, Description: description, Tags: actions.NormalizeTags(tags), Parameters: raw, AICallable: callable}})
	}
	return list
}
func (r *Registry) BuiltinNames() []string {
	names := make([]string, 0)
	for _, e := range r.builtinEntries() {
		names = append(names, e.handler.Name())
	}
	return names
}

type conflict struct{ name string }

func (c conflict) Name() string { return c.name }
func (c conflict) Run(context.Context, map[string]any) (map[string]any, error) {
	return nil, fmt.Errorf("アクション名が重複しています: %s", c.name)
}

// Handlers はツールの実行器（execution.Executor）向けのname->handlerマップを返します。
func (r *Registry) Handlers() map[string]tools.Handler {
	handlers := map[string]tools.Handler{}
	if r == nil {
		return handlers
	}
	for _, e := range r.all() {
		if e.handler == nil {
			continue
		}
		if _, exists := handlers[e.handler.Name()]; exists {
			handlers[e.handler.Name()] = conflict{e.handler.Name()}
		} else {
			handlers[e.handler.Name()] = e.handler
		}
	}
	return handlers
}

// Definitions は全ツールをfunction calling用に返す（頭脳AIに渡す）。
func (r *Registry) Definitions() []any {
	entries := r.all()
	defs := make([]any, 0, len(entries))
	seen := map[string]bool{}
	counts := map[string]int{}
	for _, e := range entries {
		if e.handler != nil {
			counts[e.handler.Name()]++
		}
	}
	for _, e := range entries {
		if e.handler != nil {
			name := e.handler.Name()
			if seen[name] || counts[name] > 1 {
				continue
			}
			seen[name] = true
			if visible, ok := e.handler.(interface{ AICallable() bool }); ok && !visible.AICallable() {
				continue
			}
		}
		if e.def == nil {
			continue
		}
		def := map[string]any{}
		for _, key := range []string{"type", "name", "description", "parameters", "strict"} {
			if value, ok := e.def[key]; ok {
				def[key] = value
			}
		}
		defs = append(defs, def)
	}
	return defs
}

// AIHandlers は直接呼び出してよいアクションだけを頭脳AIの実行器に渡す。
func (r *Registry) AIHandlers() map[string]tools.Handler {
	handlers := r.Handlers()
	for _, e := range r.all() {
		if visible, ok := e.handler.(interface{ AICallable() bool }); ok && !visible.AICallable() {
			delete(handlers, e.handler.Name())
		}
	}
	return handlers
}
