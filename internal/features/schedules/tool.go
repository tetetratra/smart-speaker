package schedules

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/tetetratra/smart-speaker/internal/tools"
)

type Tool struct {
	Service   *Service
	Operation string
}

// toolTrigger はツールの入力だけを変換し、保存データとHTTP APIのTriggerは変えない。
type toolTrigger struct{ Trigger }

func (s *toolTrigger) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	var kind string
	if err := json.Unmarshal(fields["type"], &kind); err != nil {
		return fmt.Errorf("trigger.typeを指定してください")
	}
	var mapping map[string]string
	switch kind {
	case "after":
		mapping = map[string]string{"seconds": "after_seconds"}
	case "at":
		mapping = map[string]string{"datetime": "at"}
	case "cron":
		mapping = map[string]string{"expression": "cron", "timezone": "timezone"}
	case "event":
		mapping = map[string]string{"source": "source"}
		if _, exists := fields["title"]; exists {
			mapping["title"] = "title"
		}
	default:
		return fmt.Errorf("未対応のtrigger.type: %s", kind)
	}
	for key := range fields {
		if _, ok := mapping[key]; key != "type" && !ok {
			return fmt.Errorf("trigger.type=%sでは%sは指定できません", kind, key)
		}
	}
	normalized := make(map[string]json.RawMessage, len(mapping))
	for key, target := range mapping {
		value, ok := fields[key]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("trigger.%sを指定してください", key)
		}
		normalized[target] = value
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &s.Trigger)
}

// 各分岐の全項目を必須にし、strictモードでも不要な項目を要求しない。
// https://developers.openai.com/api/docs/guides/structured-outputs#supported-schemas
func triggerVariant(kind string, properties map[string]any) map[string]any {
	required := append([]string{"type"}, sortedKeys(properties)...)
	properties["type"] = map[string]any{"type": "string", "enum": []string{kind}}
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

func (t *Tool) Name() string { return t.Operation }
func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	var req struct {
		ID       string      `json:"id"`
		ActionID string      `json:"action_id"`
		Trigger  toolTrigger `json:"trigger"`
		Event    string      `json:"event"`
	}
	data, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&req); err != nil {
		return nil, err
	}
	spec := Spec{ActionID: req.ActionID, Trigger: req.Trigger.Trigger}
	switch t.Operation {
	case "list_schedules":
		type summary struct {
			ID          string  `json:"id"`
			ActionID    string  `json:"action_id"`
			Description string  `json:"description"`
			Trigger     Trigger `json:"trigger"`
		}
		list := []summary{}
		for _, schedule := range t.Service.List() {
			desc := schedule.ActionID
			if action, err := t.Service.ResolveAction(schedule.ActionID); err == nil {
				desc = action.DisplayDescription()
			}
			list = append(list, summary{ID: schedule.ID, ActionID: schedule.ActionID, Description: desc, Trigger: schedule.Trigger})
		}
		return map[string]any{"schedules": list}, nil
	case "show_schedule":
		if req.ID == "" {
			return nil, fmt.Errorf("idを指定してください")
		}
		for _, schedule := range t.Service.List() {
			if schedule.ID == req.ID {
				return map[string]any{"schedule": schedule}, nil
			}
		}
		return nil, fmt.Errorf("スケジュールが見つかりません: %s", req.ID)
	case "register_schedule":
		schedule, err := t.Service.Create(spec, time.Now())
		return map[string]any{"schedule": schedule}, err
	case "update_schedule":
		schedule, err := t.Service.Update(req.ID, spec, time.Now())
		return map[string]any{"schedule": schedule}, err
	case "delete_schedule":
		err := t.Service.Delete(req.ID)
		return map[string]any{"deleted": err == nil}, err
	case "test_schedule":
		// strictモードでは自由な形のオブジェクトを受け取れないので、eventはJSONの文字列で受け取る。
		var event json.RawMessage
		if strings.TrimSpace(req.Event) != "" {
			event = json.RawMessage(req.Event)
		}
		if err := t.Service.Test(ctx, req.ID, event); err != nil {
			return nil, err
		}
		return map[string]any{"tested": true}, nil
	default:
		return nil, fmt.Errorf("未対応のスケジュール操作")
	}
}
func (t *Tool) Definition() map[string]any {
	props := map[string]any{}
	required := []string{}
	description := ""
	switch t.Operation {
	case "register_schedule", "update_schedule":
		description = "スケジュールは決まった時刻または記録の到着時にアクションを実行します。スケジュール自体には名前やスクリプトを保存せず、action_idとtriggerだけを指定します。紐付けるアクションはeventというobject型の唯一の必須引数を持つ必要があります。時刻で実行される場合もevent（source、title、text、metadata、created_at）が渡されます。自作アクションの処理はargs.eventで参照できます。list_actionsとshow_actionで既存アクションのID・引数を確認し、適合するものがなければregister_actionで登録してください。短い説明には実行内容だけを書き、時刻はtriggerに指定します。triggerはtypeで指定方法を選び、afterはseconds、atはdatetime、cronはexpressionとtimezoneを指定します。日時指定は実行後に削除されます。"

		variants := []any{
			triggerVariant("after", map[string]any{"seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 31536000}}),
			triggerVariant("at", map[string]any{"datetime": map[string]any{"type": "string", "format": "date-time"}}),
			triggerVariant("cron", map[string]any{"expression": map[string]any{"type": "string", "description": "例: 平日8時は0 8 * * 1-5"}, "timezone": map[string]any{"type": "string"}}),
		}
		if sources := t.sources(); len(sources) > 0 {
			names := sortedKeys(sources)
			lines := make([]string, 0, len(sources))
			for _, name := range names {
				lines = append(lines, name+": "+sources[name])
			}
			variants = append(variants,
				triggerVariant("event", map[string]any{"source": map[string]any{"type": "string", "enum": names}}),
				triggerVariant("event", map[string]any{"source": map[string]any{"type": "string", "enum": names}, "title": map[string]any{"type": "string", "description": "完全一致する記録の見出し。外部イベントではイベント名。例: user_location"}}),
			)
			description += "\n\ntriggerのtypeにeventとsourceを指定すると、時刻ではなくその種類の記録が会話に届くたびに実行され、実行後も削除されません。アクションではargs.eventで届いた記録（source・title・text・metadata・created_atを持つオブジェクト）を読めるので、trigger.titleも指定すると、同じsourceの中で見出しが完全一致する記録だけで実行します。特定の外部イベント名に反応する場合は必ずtitleを指定してください。それ以外の条件はアクションの中で絞り込みます。指定できるsource:\n" + strings.Join(lines, "\n")
		}
		props = map[string]any{"action_id": map[string]any{"type": "string", "description": "eventを必須引数に持つアクションのID。show_actionで確認する。"}, "trigger": map[string]any{"anyOf": variants}}
		required = []string{"action_id", "trigger"}
		if t.Operation == "update_schedule" {
			props["id"] = map[string]any{"type": "string", "description": "対象のスケジュールのID。show_scheduleで確認する。"}
			required = append(required, "id")
		}
	case "list_schedules":
		description = "登録済みのスケジュールのID、紐付くアクションIDと説明、発火条件を一覧します。次回日時や実行状態はshow_scheduleで確認してください。"
	case "show_schedule":
		description = "指定したIDのスケジュールの詳細を取得します。紐付くアクションID、発火条件、次回日時、前回の実行日時・状態・エラーを返します。スケジュールの実行はしません。"
		props = map[string]any{"id": map[string]any{"type": "string", "description": "詳細を確認するスケジュールのID。list_schedulesで確認する。"}}
		required = []string{"id"}
	case "delete_schedule":
		description = "ユーザーが削除を依頼したスケジュールを削除します。"
		props = map[string]any{"id": map[string]any{"type": "string", "description": "対象のスケジュールのID。show_scheduleで確認する。"}}
		required = []string{"id"}
	case "test_schedule":
		description = "保存済みのスケジュールを今すぐ1回実行して、動くかを確かめます。ユーザーがテストや試しの実行を依頼したときだけ使い、登録や更新のついでに自分の判断で使わないでください。家電の操作やremindによる通知も実際に行われます。次回日時は変わらず、日時指定のスケジュールも削除されません。アクションの例外とツールの失敗はエラーとして返ります。"
		props = map[string]any{
			"id":    map[string]any{"type": "string", "description": "対象のスケジュールのID。show_scheduleで確認する。"},
			"event": map[string]any{"type": "string", "description": "triggerのtypeがeventのスケジュールに渡す記録をJSONオブジェクトの文字列で指定する。例: {\"metadata\":{\"temperature\":29}}。sourceと、設定されている場合はtitleがスケジュールから補われる。時刻で動くスケジュールでは空文字列にする（実行時刻を含むeventが自動で渡る）。"},
		}
		required = []string{"id", "event"}
	}
	return map[string]any{"type": "function", "tags": []string{"システム", "スケジュール"}, "name": t.Name(), "description": description, "strict": true, "parameters": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
}

var _ tools.Handler = (*Tool)(nil)

func (t *Tool) sources() map[string]string {
	if t.Service == nil {
		return nil
	}
	return t.Service.Sources()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (t *Tool) Title(args map[string]any) string {
	if t.Operation != "register_schedule" && t.Operation != "update_schedule" {
		return ""
	}
	id, _ := args["action_id"].(string)
	if a, err := t.Service.ResolveAction(id); err == nil {
		return a.DisplayDescription()
	}
	return id
}
