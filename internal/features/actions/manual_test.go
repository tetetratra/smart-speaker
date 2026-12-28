package actions_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestManualExecutionUsesCommonRuntimeAndHistory(t *testing.T) {
	runtime, reg, records := setup(t)
	a, err := runtime.Store.Save("", spec("manual_private", "return {text:args.text};", false))
	if err != nil {
		t.Fatal(err)
	}
	if _, visible := reg.AIHandlers()[a.Name]; visible {
		t.Fatal("AIに非公開のアクションが公開された")
	}
	mux := http.NewServeMux()
	actions.RegisterHTTP(mux, runtime)
	req := func(method, id, body string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest(method, "/api/actions/"+id+"/execute", strings.NewReader(body)))
		return r
	}
	for _, body := range []string{`null`, `[]`, `{}`, `{"text":1}`, `{"text":"a"} {}`} {
		if r := req("POST", a.ID, body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body.String())
		}
	}
	if len(*records) != 0 {
		t.Fatal("不正な引数で処理した", *records)
	}
	if r := req("GET", a.ID, ""); r.Code != 405 {
		t.Fatal(r.Code)
	}
	if r := req("POST", "missing", `{}`); r.Code != 404 {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := req("POST", a.ID, `{"text":"確認"}`); r.Code != 200 || !strings.Contains(r.Body.String(), `"text":"確認"`) {
		t.Fatal(r.Code, r.Body.String())
	}
	if len(*records) != 2 || (*records)[0].Source != a.Name || (*records)[0].UserAlreadyKnows || (*records)[1].Source != "screen_operation" {
		t.Fatal(*records)
	}
	for _, rec := range *records {
		if rec.ModelShouldRespond || rec.Subscribable {
			t.Fatal("手動操作で応答を要求した", rec)
		}
	}
	if r := req("POST", "builtin:set_whiteboard", `{"blocks":[{"type":"markdown","text":"動作確認"}]}`); r.Code != 200 {
		t.Fatal(r.Code, r.Body.String())
	}
	failing, err := runtime.Store.Save("", spec("manual_fail", `throw new Error("失敗");`, false))
	if err != nil {
		t.Fatal(err)
	}
	if r := req("POST", failing.ID, `{"text":"確認"}`); r.Code != 500 || !strings.Contains(r.Body.String(), "失敗") {
		t.Fatal(r.Code, r.Body.String())
	}
	if r := req("PUT", a.ID, `{}`); r.Code != 405 {
		t.Fatal(r.Code)
	}
	if r := req("DELETE", a.ID, ""); r.Code != 405 {
		t.Fatal(r.Code)
	}
	if len(runtime.Store.List()) != 2 {
		t.Fatal("executeへのDELETEでアクションを削除した")
	}
}

func TestTagsAcrossStoreHTTPAndTools(t *testing.T) {
	runtime, reg, _ := setup(t)
	input := map[string]any{"name": "tagged_action", "description": "確認", "short_description": "確認", "parameters": `{"type":"object"}`, "script": `return {};`, "ai_callable": false, "tags": []string{" 家電 ", "家電", "", "生活"}}
	out := call(t, reg, "register_action", input)
	if out["error"] != nil {
		t.Fatal(out)
	}
	a := runtime.Store.List()[0]
	if !reflect.DeepEqual(a.Tags, []string{"家電", "生活"}) {
		t.Fatal(a.Tags)
	}
	a.Tags[0] = "上書き"
	if runtime.Store.List()[0].Tags[0] != "家電" {
		t.Fatal("一覧からストアが変更された")
	}
	mux := http.NewServeMux()
	actions.RegisterHTTP(mux, runtime)
	r := httptest.NewRecorder()
	mux.ServeHTTP(r, httptest.NewRequest("GET", "/api/actions", nil))
	var list struct {
		Actions []actions.Action `json:"actions"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, act := range list.Actions {
		if act.Tags == nil {
			t.Fatal("未設定は空配列にする", act.Name)
		}
	}
	delete(input, "tags")
	input["id"] = a.ID
	if result := call(t, reg, "update_action", input); result["error"] != nil {
		t.Fatal(result)
	}
	if !reflect.DeepEqual(runtime.Store.List()[0].Tags, []string{"家電", "生活"}) {
		t.Fatal("省略時に消えた")
	}
	input["tags"] = []string{}
	if result := call(t, reg, "update_action", input); result["error"] != nil {
		t.Fatal(result)
	}
	if tags := runtime.Store.List()[0].Tags; tags == nil || len(tags) != 0 {
		t.Fatal(tags)
	}
}

func TestManualDeliveryFailureIsNotMaskedByParentAction(t *testing.T) {
	runtime, _, _ := setup(t)
	calls := 0
	runtime.Deliver = func(context.Context, types.ConversationInput) error {
		calls++
		if calls == 1 {
			return fmt.Errorf("履歴の送信失敗")
		}
		return nil
	}
	a, err := runtime.Store.Save("", spec("manual_ignores_child_result", `set_whiteboard({content:args.text}); return {completed:true};`, false))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.ExecuteManual(context.Background(), a.ID, map[string]any{"text": "確認"}); err == nil || !strings.Contains(err.Error(), "履歴の送信失敗") {
		t.Fatal(err)
	}
}

func TestManualNestedActionsOnlyDisplayRoot(t *testing.T) {
	runtime, _, records := setup(t)
	if _, err := runtime.Store.Save("", spec("nested_note", `return set_whiteboard({content:args.text});`, false)); err != nil {
		t.Fatal(err)
	}
	parent, err := runtime.Store.Save("", spec("parent_note", `return nested_note(args);`, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"確認", ""} {
		*records = nil
		_, err = runtime.ExecuteManual(t.Context(), parent.ID, map[string]any{"text": text})
		if (err != nil) != (text == "") {
			t.Fatal(err)
		}
		var names []string
		for _, record := range *records {
			if record.Role != types.RoleTool {
				continue
			}
			names = append(names, record.Source)
			if record.UserAlreadyKnows != (record.Source != parent.Name) {
				t.Fatal(record)
			}
		}
		if !reflect.DeepEqual(names, []string{"set_whiteboard", "nested_note", "parent_note"}) {
			t.Fatal(names)
		}
	}
}
