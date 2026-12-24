package actions

import (
	"encoding/json"
	"fmt"
)

// AcceptsScheduleEvent は、スケジュールが渡すeventを唯一の必須引数として受け取れる定義か判断する。
func (a Action) AcceptsScheduleEvent() bool {
	if a.Kind == "builtin" && !a.AICallable {
		return false
	}
	var params struct {
		Type       string                     `json:"type"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if json.Unmarshal(a.Parameters, &params) != nil || params.Type != "object" || len(params.Properties) != 1 || len(params.Required) != 1 || params.Required[0] != "event" {
		return false
	}
	var field struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(params.Properties["event"], &field) == nil && field.Type == "object"
}

// ScheduledAction は既存の一覧からIDで解決する。名前の重複・引数変更・削除を実行時にも検知する。
func ScheduledAction(list []Action, id string) (Action, error) {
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
		if count != 1 || !a.AcceptsScheduleEvent() {
			return Action{}, fmt.Errorf("event引数だけを必須に持つ実行可能なアクションを指定してください: %s", a.Name)
		}
		return a, nil
	}
	return Action{}, fmt.Errorf("アクションが見つかりません: %s", id)
}

func (a Action) DisplayDescription() string {
	if a.ShortDescription != "" {
		return a.ShortDescription
	}
	return a.Name
}
