package registry

import (
	"context"

	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/events"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/navigation"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/theme"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/features/whiteboard"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// Registry はツール定義とハンドラをまとめて管理します。
// プラグインのツールは呼ぶたびに取り直すので、MCP の認可の直後に増えたツールもすぐ頭脳AIと実行器に渡ります。
type Registry struct {
	entries     []entry
	pluginTools func() []tools.Handler
}

type entry struct {
	def     map[string]any
	handler tools.Handler
}

// Config はツールの生成に必要な設定を持ちます。
type Config struct {
	AppContext context.Context
	WakeMode   *wakemode.Store
	Theme      *theme.Store
	Displays   *display.Store
	Schedules  *schedules.Service
	Memory     *memory.Store
	Deliver    func(context.Context, types.ConversationInput) error
	// PluginTools は、いま使えるプラグインのツールを返す。Definitions と Handlers のたびに呼ぶ。
	// tools.DefinitionProvider を実装しないものは登録しない。
	PluginTools func() []tools.Handler
}

// New は利用可能なツールをまとめて登録します。
func New(cfg Config) *Registry {
	var entries []entry

	whiteboardTool := whiteboard.New()
	navigationTool := &navigation.Tool{}
	toolEntries := []entry{
		{def: whiteboardTool.Definition(), handler: whiteboardTool},
		{def: navigationTool.Definition(), handler: navigationTool},
	}
	if cfg.WakeMode != nil {
		for _, readOnly := range []bool{true, false} {
			t := &wakemode.Tool{Store: cfg.WakeMode, ReadOnly: readOnly}
			toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
		}
	}
	if cfg.Deliver != nil {
		t := &events.Tool{Deliver: cfg.Deliver}
		toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
	}
	if cfg.Theme != nil {
		t := &theme.Tool{Store: cfg.Theme}
		toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
	}
	if cfg.Displays != nil {
		for _, readOnly := range []bool{true, false} {
			t := &display.Tool{Store: cfg.Displays, ReadOnly: readOnly}
			toolEntries = append(toolEntries, entry{def: t.Definition(), handler: t})
		}
	}
	if cfg.Schedules != nil {
		for _, operation := range []string{"register_schedule", "list_schedules", "update_schedule", "delete_schedule", "test_schedule"} {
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

	for _, e := range toolEntries {
		entries = append(entries, e)
	}

	return &Registry{entries: entries, pluginTools: cfg.PluginTools}
}

// all は、組み込みのツールのあとに、いま使えるプラグインのツールを並べて返す。
func (r *Registry) all() []entry {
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
		handlers[e.handler.Name()] = e.handler
	}
	return handlers
}

// Definitions は全ツールをfunction calling用に返す（頭脳AIに渡す）。
func (r *Registry) Definitions() []any {
	entries := r.all()
	defs := make([]any, 0, len(entries))
	for _, e := range entries {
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
