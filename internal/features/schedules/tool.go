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

const directScriptExample = `set_whiteboard({blocks: [{type: "markdown", text: "スケジュールを実行しました"}]});`

const remindScriptExample = `remind({text: "時間になったので、休憩するよう伝えてください"});`

const temperatureScriptExample = `const temperature = event.metadata.temperature;
if (temperature >= 28) {
  set_whiteboard({blocks: [{type: "markdown", text: "室温は" + temperature + "℃です"}]});
  remind({text: "室温が" + temperature + "℃です。暑さに注意するよう伝えてください"});
}`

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
		ID      string      `json:"id"`
		Name    string      `json:"name"`
		Script  string      `json:"script"`
		Trigger toolTrigger `json:"trigger"`
		Event   string      `json:"event"`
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
	spec := Spec{Name: req.Name, Script: req.Script, Trigger: req.Trigger.Trigger}
	switch t.Operation {
	case "list_schedules":
		list := t.Service.List()
		names := make([]string, 0, len(list))
		for _, schedule := range list {
			names = append(names, schedule.Name)
		}
		return map[string]any{"schedules": names}, nil
	case "show_schedule":
		if req.Name == "" {
			return nil, fmt.Errorf("nameを指定してください")
		}
		// 同名の登録を許しているため、一致した全件をID付きで返す。
		var matches []Schedule
		for _, schedule := range t.Service.List() {
			if schedule.Name == req.Name {
				matches = append(matches, schedule)
			}
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("スケジュールが見つかりません: %s", req.Name)
		}
		return map[string]any{"schedules": matches}, nil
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
		description = "スケジュールは、カレンダーの予定とは別の、アプリが決まったときに自動で実行する処理です。ユーザーが依頼した処理をJavaScriptのスケジュールとして永続化します。登録済みのアクション（内蔵ツール、MCPツール、自作JavaScript）を名前で直接呼べます。引数はJSONオブジェクトです。例: set_whiteboard({blocks: [{type: \"markdown\", text: \"お知らせ\"}]})。失敗はerror付きオブジェクトで返します。非同期ツールは受付結果だけを返し、後続結果も履歴に記録するだけで発話しません。remind({text: \"指示\"})はAIに応答させたいときだけ使います。構造化したイベントを発行するときはpublish_eventを直接呼びます。利用可能なアクションの名前はlist_actionsで、引数や具体的な中身はshow_actionで確認できます。Node.jsのAPIやPromiseによる非同期処理は使えません。triggerはtypeで指定方法を選び、その種類の項目だけを渡します。afterはseconds（指定秒後）、atはdatetime（時差付きRFC3339日時）、cronはexpression（分・時・日・月・曜日の5項目）とtimezone（通常Asia/Tokyo）を指定します。ユーザーに知らせる必要がない処理ではremindを呼ばず、publish_eventを呼ぶ場合もmodel_should_respond=falseにします。現在日時から次回日時を計算し、登録後に次回日時を確認してください。いつ実行するか（「1分後に」「毎朝8時に」など）はtriggerだけで表し、scriptには含めないでください。日時指定のスケジュールは実行後に自動で削除されます。"
		description += fmt.Sprintf("\n\nscriptの記述例（時刻と頻度はtriggerに指定）:\n例1: ツールを直接呼び、発話せず画面へ残す。\n%s\n\n例2: AIに応答させるリマインダー。\n%s\n\n例3: triggerのtypeをevent、sourceをswitchbot_temperatureに指定できる場合、届いた室温の記録を読み、28℃以上のときだけ画面に出してリマインダーで知らせる。\n%s", directScriptExample, remindScriptExample, temperatureScriptExample)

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
			description += "\n\ntriggerのtypeにeventとsourceを指定すると、時刻ではなくその種類の記録が会話に届くたびに実行され、実行後も削除されません。スクリプトではevent変数で届いた記録（source・title・text・metadata・created_atを持つオブジェクト）を読めるので、trigger.titleも指定すると、同じsourceの中で見出しが完全一致する記録だけで実行します。特定の外部イベント名に反応する場合は必ずtitleを指定してください。それ以外の条件はスクリプトで絞り込みます。指定できるsource:\n" + strings.Join(lines, "\n")
		}
		props = map[string]any{"name": map[string]any{"type": "string", "description": "スケジュールの内容を表す短い名前。例: 室温を知らせる"}, "script": map[string]any{"type": "string", "description": "実行するJavaScript。ツール説明の3例を参考にアクション名を直接関数として呼ぶ。時刻や頻度はtriggerに指定する。"}, "trigger": map[string]any{"anyOf": variants}}
		required = []string{"name", "script", "trigger"}
		if t.Operation == "update_schedule" {
			props["id"] = map[string]any{"type": "string", "description": "対象のスケジュールのID。show_scheduleで確認する。"}
			required = append(required, "id")
		}
	case "list_schedules":
		description = "登録済みのスケジュール（カレンダーの予定ではなく、アプリが自動で実行する処理）の名前だけを一覧します。具体的な中身やID・次回日時・状態はshow_scheduleで確認してください。"
	case "show_schedule":
		description = "指定した名前のスケジュールの詳細を取得します。ID、スクリプト、発火条件、次回日時、前回の実行日時・状態・エラーを返します。同名の登録がある場合は一致する全件を返します。スケジュールの実行はしません。"
		props = map[string]any{"name": map[string]any{"type": "string", "description": "詳細を確認するスケジュールの正確な名前。list_schedulesで確認する。"}}
		required = []string{"name"}
	case "delete_schedule":
		description = "ユーザーが削除を依頼したスケジュールを削除します。"
		props = map[string]any{"id": map[string]any{"type": "string", "description": "対象のスケジュールのID。show_scheduleで確認する。"}}
		required = []string{"id"}
	case "test_schedule":
		description = "保存済みのスケジュールを今すぐ1回実行して、動くかを確かめます。ユーザーがテストや試しの実行を依頼したときだけ使い、登録や更新のついでに自分の判断で使わないでください。家電の操作やremindによる通知も実際に行われます。次回日時は変わらず、日時指定のスケジュールも削除されません。スクリプトの例外とツールの失敗はエラーとして返ります。"
		props = map[string]any{
			"id":    map[string]any{"type": "string", "description": "対象のスケジュールのID。show_scheduleで確認する。"},
			"event": map[string]any{"type": "string", "description": "triggerのtypeがeventのスケジュールに渡す記録をJSONオブジェクトの文字列で指定する。例: {\"metadata\":{\"temperature\":29}}。sourceと、設定されている場合はtitleがスケジュールから補われる。時刻で動くスケジュールでは空文字列にする。"},
		}
		required = []string{"id", "event"}
	}
	return map[string]any{"type": "function", "name": t.Name(), "description": description, "strict": true, "parameters": map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}}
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
	title, _ := args["name"].(string)
	return title
}
