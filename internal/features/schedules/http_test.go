package schedules

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSchedulesAPIRegistersUpdatesAndDeletes(t *testing.T) {
	service, _ := New(filepath.Join(t.TempDir(), "schedules.json"), nil)
	mux := http.NewServeMux()
	RegisterHTTP(mux, service, nil)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	rec := request("POST", "/api/schedules", `{"name":"仕事","script":"toolcall(\"set_wake_word_required\", {\"required\":true})","trigger":{"cron":"0 8 * * 1-5","timezone":"Asia/Tokyo"}}`)
	if rec.Code != 201 {
		t.Fatal(rec.Code, rec.Body)
	}
	var data struct {
		Schedule Schedule `json:"schedule"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	id := data.Schedule.ID
	if rec = request("GET", "/api/schedules", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), id) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec = request("PATCH", "/api/schedules/"+id, `{"enabled":false}`); rec.Code != 405 {
		t.Fatal("停止・再開は提供しません", rec.Code)
	}
	if rec = request("PUT", "/api/schedules/"+id, `{"name":"変更","script":"remind(\"変更後の指示\")","trigger":{"after_seconds":600}}`); rec.Code != 200 || service.List()[0].Script != `remind("変更後の指示")` {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec = request("POST", "/api/schedules", `{"name":"不正な構文","script":"function (","trigger":{"after_seconds":10}}`); rec.Code != 400 {
		t.Fatal("構文不正のJSを受理しました", rec.Code)
	}
	if rec = request("DELETE", "/api/schedules/"+id, ""); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	if rec = request("DELETE", "/api/schedules/"+id, ""); rec.Code != 404 {
		t.Fatal(rec.Code)
	}
}

func TestSchedulesAPIListsSources(t *testing.T) {
	service, _ := New(filepath.Join(t.TempDir(), "schedules.json"), nil)
	service.SetSources(map[string]string{"source_b": "Bの説明", "source_a": "Aの説明"})
	mux := http.NewServeMux()
	RegisterHTTP(mux, service, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/schedules", nil))
	var data struct {
		Sources []triggerSource `json:"sources"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	want := []triggerSource{{"source_a", "Aの説明"}, {"source_b", "Bの説明"}}
	if len(data.Sources) != len(want) || data.Sources[0] != want[0] || data.Sources[1] != want[1] {
		t.Fatalf("sources = %+v, want %+v", data.Sources, want)
	}
}

// テスト実行が、一度きりのスケジュールや次回実行日時を消費しないことを確認する。
func TestSchedulesAPITestRunsSavedScriptWithoutChangingTrigger(t *testing.T) {
	var delivered []Delivery
	service, err := New(filepath.Join(t.TempDir(), "schedules.json"), func(_ context.Context, d Delivery) error {
		delivered = append(delivered, d)
		if d.Script == `throw new Error("失敗")` {
			return errors.New("実行エラー")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	service.SetSources(map[string]string{"user_location": "居場所"})
	mux := http.NewServeMux()
	RegisterHTTP(mux, service, nil)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	timed, err := service.Create(Spec{Name: "消灯", Script: `toolcall("light", {})`, Trigger: Trigger{AfterSeconds: 3600}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	eventSchedule, err := service.Create(Spec{Name: "帰宅", Script: `event.metadata.place`, Trigger: Trigger{Source: "user_location"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	failed, err := service.Create(Spec{Name: "失敗", Script: `throw new Error("失敗")`, Trigger: Trigger{Cron: "0 9 * * *"}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	before := service.List()
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/api/schedules/" + timed.ID + "/test", "{}", 200},
		{"POST", "/api/schedules/" + eventSchedule.ID + "/test", `{"event":{"metadata":{"place":"自宅","previous_place":"外出中"}}}`, 200},
		{"POST", "/api/schedules/" + eventSchedule.ID + "/test", "{}", 400},
		{"POST", "/api/schedules/" + eventSchedule.ID + "/test", `{"event":null}`, 400},
		{"POST", "/api/schedules/" + eventSchedule.ID + "/test", `{"event":[]}`, 400},
		{"POST", "/api/schedules/" + eventSchedule.ID + "/test", `{"event":{"source":"other"}}`, 400},
		{"POST", "/api/schedules/" + timed.ID + "/test", `{"event":{}}`, 400},
		{"POST", "/api/schedules/" + timed.ID + "/test", `{"extra":true}`, 400},
		{"POST", "/api/schedules/" + timed.ID + "/test", `{} {}`, 400},
		{"GET", "/api/schedules/" + timed.ID + "/test", "", 405},
		{"DELETE", "/api/schedules/" + timed.ID + "/test", "", 405},
		{"POST", "/api/schedules/missing/test", "{}", 404},
		{"POST", "/api/schedules/" + failed.ID + "/test", "{}", 500},
	} {
		rec := request(tc.method, tc.path, tc.body)
		if rec.Code != tc.status {
			t.Errorf("%s %s %s: status=%d body=%s", tc.method, tc.path, tc.body, rec.Code, rec.Body.String())
		}
	}
	if !reflect.DeepEqual(before, service.List()) {
		t.Fatal("テストでスケジュールの日時・実行状態が変わりました")
	}
	if len(delivered) != 3 || !delivered[0].Test || delivered[0].Script != timed.Script || !delivered[1].Test {
		t.Fatalf("テスト経路が不正です: %+v", delivered)
	}
	var payload map[string]any
	if err := json.Unmarshal(delivered[1].Event, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["source"] != "user_location" || payload["created_at"] == nil || payload["metadata"].(map[string]any)["place"] != "自宅" {
		t.Fatal(payload)
	}
	reloaded, err := New(service.path, nil)
	if err != nil {
		t.Fatal(err)
	}
	beforeJSON, _ := json.Marshal(before)
	reloadedJSON, _ := json.Marshal(reloaded.List())
	if string(beforeJSON) != string(reloadedJSON) {
		t.Fatal("保存済みのスケジュールが変わりました", err)
	}
}
