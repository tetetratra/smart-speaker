package automations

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

const directScriptExample = `toolcall("set_whiteboard", {content: "予約を実行しました"});`

const remindScriptExample = `remind("時間になったので、休憩するよう伝えてください");`

const temperatureScriptExample = `const temperature = event.metadata.temperature;
if (temperature >= 28) {
  toolcall("set_whiteboard", {content: "室温は" + temperature + "℃です"});
  remind("室温が" + temperature + "℃です。暑さに注意するよう伝えてください");
}`

type Tool struct {
	Service   *Service
	Operation string
}

// toolSchedule はツールの入力だけを変換し、保存データとHTTP APIのScheduleは変えない。
type toolSchedule struct{ Schedule }

func (s *toolSchedule) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	var kind string
	if err := json.Unmarshal(fields["type"], &kind); err != nil {
		return fmt.Errorf("schedule.typeを指定してください")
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
	default:
		return fmt.Errorf("未対応のschedule.type: %s", kind)
	}
	for key := range fields {
		if _, ok := mapping[key]; key != "type" && !ok {
			return fmt.Errorf("schedule.type=%sでは%sは指定できません", kind, key)
		}
	}
	normalized := make(map[string]json.RawMessage, len(mapping))
	for key, target := range mapping {
		value, ok := fields[key]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("schedule.%sを指定してください", key)
		}
		normalized[target] = value
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &s.Schedule)
}

// 各分岐の全項目を必須にし、strictモードでも不要な項目を要求しない。
// https://developers.openai.com/api/docs/guides/structured-outputs#supported-schemas
func scheduleVariant(kind string, properties map[string]any) map[string]any {
	required := append([]string{"type"}, sortedKeys(properties)...)
	properties["type"] = map[string]any{"type": "string", "enum": []string{kind}}
	return map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false}
}

func (t *Tool) Name() string { return t.Operation }
func (t *Tool) Run(ctx context.Context, args map[string]any) (map[string]any, error) {
	var req struct {
		ID       string       `json:"id"`
		Name     string       `json:"name"`
		Script   string       `json:"script"`
		Schedule toolSchedule `json:"schedule"`
		Event    string       `json:"event"`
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
	spec := Spec{Name: req.Name, Script: req.Script, Schedule: req.Schedule.Schedule}
	switch t.Operation {
	case "list_jobs":
		return map[string]any{"jobs": t.Service.List()}, nil
	case "register_job":
		job, err := t.Service.Create(spec, time.Now())
		return map[string]any{"job": job}, err
	case "update_job":
		job, err := t.Service.Update(req.ID, spec, time.Now())
		return map[string]any{"job": job}, err
	case "delete_job":
		err := t.Service.Delete(req.ID)
		return map[string]any{"deleted": err == nil}, err
	case "test_job":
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
		return nil, fmt.Errorf("未対応の予約操作")
	}
}
func (t *Tool) Definition() map[string]any {
	props := map[string]any{}
	required := []string{}
	description := ""
	switch t.Operation {
	case "register_job", "update_job":
		description = "ユーザーが依頼した処理をJavaScriptの予約ジョブとして永続化します。JSへ公開されるアプリの関数はtoolcallとremindだけです。switchbot_execute_sceneなどのツール名そのものはJSの関数ではありません。必ずtoolcallへツール名の文字列と引数オブジェクトを渡します。toolcall(name, args)は登録済みツールを同期で直接実行して結果を返します。失敗はerror付きオブジェクトで返します。非同期ツールは受付結果だけを返し、後続結果も履歴に記録するだけで発話しません。remind(text)はAIに応答させたいときだけ使います。Node.jsのAPIやPromiseによる非同期処理は使えません。scheduleはtypeで指定方法を選び、その種類の項目だけを渡します。afterはseconds（指定秒後）、atはdatetime（時差付きRFC3339日時）、cronはexpression（分・時・日・月・曜日の5項目）とtimezone（通常Asia/Tokyo）を指定します。ユーザーに知らせる必要がない処理はtoolcallだけを使い、remindは呼びません。現在日時から予定を計算し、登録後に次回日時を確認してください。いつ実行するか（「1分後に」「毎朝8時に」など）はscheduleだけで表し、nameとscriptには含めないでください。日時指定の予約は実行後に自動で削除されます。"
		description += fmt.Sprintf("\n\nscriptの記述例（時刻と頻度はscheduleに指定）:\n例1: ツールを直接呼び、発話せず画面へ残す。\n%s\n\n例2: AIに応答させるリマインダー。\n%s\n\n例3: scheduleのtypeをevent、sourceをswitchbot_temperatureに指定できる場合、届いた室温の記録を読み、28℃以上のときだけ画面に出してリマインダーで知らせる。\n%s", directScriptExample, remindScriptExample, temperatureScriptExample)

		variants := []any{
			scheduleVariant("after", map[string]any{"seconds": map[string]any{"type": "integer", "minimum": 1, "maximum": 31536000}}),
			scheduleVariant("at", map[string]any{"datetime": map[string]any{"type": "string", "format": "date-time"}}),
			scheduleVariant("cron", map[string]any{"expression": map[string]any{"type": "string", "description": "例: 平日8時は0 8 * * 1-5"}, "timezone": map[string]any{"type": "string"}}),
		}
		if sources := t.sources(); len(sources) > 0 {
			names := sortedKeys(sources)
			lines := make([]string, 0, len(sources))
			for _, name := range names {
				lines = append(lines, name+": "+sources[name])
			}
			variants = append(variants, scheduleVariant("event", map[string]any{"source": map[string]any{"type": "string", "enum": names}}))
			description += "\n\nscheduleのtypeにeventとsourceを指定すると、時刻ではなくその種類の記録が会話に届くたびに実行され、実行後も削除されません。スクリプトではevent変数で届いた記録（source・title・text・metadata・created_atを持つオブジェクト）を読めるので、条件の絞り込みはスクリプトの中で書きます。指定できるsource:\n" + strings.Join(lines, "\n")
		}
		props = map[string]any{"name": map[string]any{"type": "string", "description": "予約の内容を表す短い名前。時刻・頻度は含めない。例: 室温を知らせる"}, "script": map[string]any{"type": "string", "description": "予定時刻に実行するJavaScript。ツール説明の3例を参考にtoolcallとremindを使う。ツール名を直接JSの関数として呼ばない。時刻や頻度はscheduleに指定する。"}, "schedule": map[string]any{"anyOf": variants}}
		required = []string{"name", "script", "schedule"}
		if t.Operation == "update_job" {
			props["id"] = map[string]any{"type": "string"}
			required = append(required, "id")
		}
	case "list_jobs":
		description = "登録済みの予約ジョブとID・次回日時・状態を確認します。"
	case "delete_job":
		description = "ユーザーが削除を依頼した予約ジョブを削除します。"
		props = map[string]any{"id": map[string]any{"type": "string"}}
		required = []string{"id"}
	case "test_job":
		description = "保存済みの予約ジョブを今すぐ1回実行して、動くかを確かめます。ユーザーがテストや試しの実行を依頼したときだけ使い、登録や更新のついでに自分の判断で使わないでください。家電の操作やremindによる通知も実際に行われます。次回日時は変わらず、日時指定の予約も削除されません。スクリプトの例外とツールの失敗はエラーとして返ります。"
		props = map[string]any{
			"id":    map[string]any{"type": "string"},
			"event": map[string]any{"type": "string", "description": "scheduleのtypeがeventの予約に渡す記録をJSONオブジェクトの文字列で指定する。例: {\"metadata\":{\"temperature\":29}}。sourceは予約から補われる。時刻で動く予約では空文字列にする。"},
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
	if t.Operation != "register_job" && t.Operation != "update_job" {
		return ""
	}
	title, _ := args["name"].(string)
	return title
}
