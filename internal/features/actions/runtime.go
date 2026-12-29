package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/tools"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/tools/javascript"
	"github.com/tetetratra/smart-speaker/internal/types"
)

type Runtime struct {
	Store    *Store
	Builtins func() []Action
	Names    func() []string
	Execute  func(context.Context, types.ToolRequest) types.ToolResultRecord
	Title    func(string, json.RawMessage) string
	Deliver  func(context.Context, types.ConversationInput) error
}
type handler struct {
	runtime *Runtime
	action  Action
}

func (h *handler) Name() string { return h.action.Name }

// Title は共通のツール見出しに、一覧と同じ簡潔な説明を添える。
func (h *handler) Title(_ map[string]any) string { return h.action.ShortDescription }
func (h *handler) Definition() map[string]any {
	var parameters map[string]any
	_ = json.Unmarshal(h.action.Parameters, &parameters)
	return map[string]any{"type": "function", "name": h.Name(), "description": h.action.Description, "parameters": parameters, "strict": false}
}
func (r *Runtime) Handlers() []tools.Handler {
	var out []tools.Handler
	if r.Store != nil {
		for _, a := range r.Store.List() {
			out = append(out, &handler{r, a})
		}
	}
	return out
}
func (h *handler) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	resolved, err := schema(h.action.Parameters)
	if err != nil {
		return nil, err
	}
	if err := resolved.Validate(args); err != nil {
		return nil, fmt.Errorf("引数: %w", err)
	}
	return h.runtime.runScript(ctx, h.action.Script, args)
}

// runScript は登録済みアクションと一時実行で同じ実行器・履歴経路を使う。
func (r *Runtime) runScript(ctx context.Context, source string, args map[string]any) (map[string]any, error) {
	if r.Names == nil || r.Execute == nil {
		return nil, fmt.Errorf("アクションの実行経路がありません")
	}
	var deliveryErr error
	if !execution.HasObserver(ctx) {
		ctx = execution.WithObserver(ctx, func(child context.Context, req types.ToolRequest, result types.ToolResultRecord) error {
			title := req.Name
			if r.Title != nil {
				title = r.Title(req.Name, req.Arguments)
			}
			if deliveryErr != nil {
				return deliveryErr
			}
			if r.Deliver == nil {
				deliveryErr = fmt.Errorf("履歴の送信経路がありません")
			} else {
				deliveryErr = execution.Record(child, req, result, title, true, r.Deliver)
			}
			return deliveryErr
		})
	}
	output, err := javascript.Run(ctx, source, true, args, nil, r.Names(), func(child context.Context, name string, input map[string]any) (map[string]any, error) {
		if deliveryErr != nil {
			return nil, deliveryErr
		}
		out := Invoke(child, name, input, r.Execute)
		if deliveryErr != nil {
			return nil, deliveryErr
		}
		return out, nil
	})
	if deliveryErr != nil {
		return nil, deliveryErr
	}
	return output, err
}

// Invoke は子の識別情報を付け、親の期限と履歴の送信経路を引き継いで呼ぶ。
func Invoke(ctx context.Context, name string, args map[string]any, execute func(context.Context, types.ToolRequest) types.ToolResultRecord) map[string]any {
	raw, _ := json.Marshal(args)
	req := types.ToolRequest{ToolCallID: uuid.NewString(), Name: name, Arguments: raw, GenerationID: execution.Request(ctx).GenerationID}
	meta := map[string]any{}
	_ = json.Unmarshal(execution.DeliveryContext(ctx), &meta)
	meta["delivery"] = "history_only"
	meta["call_id"], meta["tool_name"] = req.ToolCallID, name
	contextRaw, _ := json.Marshal(meta)
	result := execute(execution.WithDeliveryContext(ctx, contextRaw), req)
	var out map[string]any
	if json.Unmarshal(result.Output, &out) != nil || out == nil {
		return map[string]any{"error": "アクションの戻り値がJSONオブジェクトではありません"}
	}
	return out
}

func (h *handler) AICallable() bool { return h.action.AICallable }

func (r *Runtime) List() []Action {
	list := r.Store.List()
	if r.Builtins != nil {
		list = append(list, r.Builtins()...)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

// ResolveAction は一覧からIDで実行可能なアクションを解決する。手動・スケジュールの両方で重複名を拒否する。
func ResolveAction(list []Action, id string) (Action, error) {
	for _, a := range list {
		if a.ID != id {
			continue
		}
		count := 0
		for _, other := range list {
			if other.Name == a.Name {
				count++
			}
		}
		if count != 1 || (a.Kind == "builtin" && !a.AICallable) {
			return Action{}, fmt.Errorf("アクション名が重複しているため実行できません: %s", a.Name)
		}
		return a, nil
	}
	return Action{}, fmt.Errorf("アクションが見つかりません: %s: %w", id, os.ErrNotExist)
}
