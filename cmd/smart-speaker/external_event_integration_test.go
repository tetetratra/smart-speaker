package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/brain"
	"github.com/tetetratra/smart-speaker/internal/components/conversationflow"
	"github.com/tetetratra/smart-speaker/internal/components/conversationrecorder"
	"github.com/tetetratra/smart-speaker/internal/components/gateway"
	"github.com/tetetratra/smart-speaker/internal/components/schedule"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/events"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/schedules/script"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestExternalEventThroughHTTP(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	requests := make(chan struct{}, 1)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case requests <- struct{}{}:
		default:
		}
		http.Error(w, "unexpected call", http.StatusBadRequest)
	}))
	defer api.Close()
	history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
	if err != nil {
		t.Fatal(err)
	}
	gw := gateway.New()
	var runner *script.Runner
	svc, err := schedules.New(filepath.Join(t.TempDir(), "schedules.json"), func(ctx context.Context, d schedules.Delivery) error {
		return runner.Run(ctx, d.ID, d.ActionID, d.Event, d.Test)
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetSources(map[string]string{events.ExternalSource: events.ExternalSourceDescription})
	scheduleStage := schedule.New(svc)
	actionStore, err := actions.New(filepath.Join(t.TempDir(), "actions.json"))
	if err != nil {
		t.Fatal(err)
	}
	services := runtimeServices{AppContext: ctx, Deliver: gw.Deliver, Schedules: svc, History: history,
		Actions: &actions.Runtime{Store: actionStore, Deliver: gw.Deliver}}

	reg := buildToolRegistry(nil, services)
	executor := execution.NewDynamic(reg.Handlers)
	runner = script.New(executor.Execute, scheduleStage.Deliver).WithActions(svc.ResolveAction).WithTitle(executor.Title)
	gen := generation.NewStore()
	flow, err := conversationflow.NewStage(conversationflow.Config{Generation: gen, Pause: playbackpause.NewStore()})
	if err != nil {
		t.Fatal(err)
	}
	brainStage, err := brain.NewStage(brain.Config{APIKey: "local", Endpoint: api.URL, Model: "local", Client: api.Client(), Tools: reg.Definitions, Executor: executor, History: history, Generation: gen})
	if err != nil {
		t.Fatal(err)
	}
	g := graph.New()
	recorder := conversationrecorder.NewStage(conversationrecorder.Config{History: history})
	// Graph.Run の終了だけでは記録係のファイル保存が終わったことを保証しない。
	// 一時ディレクトリを削除する前に、記録係の終了も待つ。
	recorderDone := make(chan struct{})
	runRecorder := recorder.Run
	recorder.Run = func(ctx context.Context) {
		defer close(recorderDone)
		runRecorder(ctx)
	}
	wireGraph(g, appStages{gateway: gw.Stage(), recorder: recorder, flow: flow, brain: brainStage, schedule: scheduleStage.Stage()})
	done := make(chan error, 1)
	go func() { done <- g.Run(ctx) }()
	defer func() { cancel(); <-done; <-recorderDone; _ = g.Close() }()
	phone := scheduledFixture(t, services.Actions, "phone_fixture", "端末利用", `if (args.event.metadata.name === "iphone_activity" && args.event.metadata.payload.locked === false) { set_whiteboard({content: "端末利用を受信"}); }`)
	if _, err = svc.Create(schedules.Spec{ActionID: phone.ID, Trigger: schedules.Trigger{Source: events.ExternalSource, Title: "iphone_activity"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	locationAction := scheduledFixture(t, services.Actions, "location_fixture", "場所の変化", `if (args.event.metadata.name === "user_location") {
	const old = query_conversation_history({where:{source:"external_event",title:"user_location",created_at:{lt:args.event.created_at}},limit:1});
	if (old.error) throw new Error(old.error);
	const previous = old.records[0] ? JSON.parse(old.records[0].text).payload : null;
	if (previous?.place && previous.place !== args.event.metadata.payload?.place) {
		set_whiteboard({content: "場所が変わった"});
	}
}`)
	if _, err = svc.Create(schedules.Spec{ActionID: locationAction.ID, Trigger: schedules.Trigger{Source: events.ExternalSource, Title: "user_location"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	server, chat, err := buildHTTPServer(app.Config{WebDistDir: t.TempDir()}, nil, services)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { closeHTTPServer(server); closeStages(chat) }()
	local := httptest.NewServer(server.Handler)
	defer local.Close()
	call := func(name string, args map[string]any) map[string]any {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		got := executor.Execute(ctx, types.ToolRequest{Name: name, Arguments: raw})
		var result map[string]any
		if err := json.Unmarshal(got.Output, &result); err != nil || result["error"] != nil {
			t.Fatalf("%s: %s (%v)", name, got.Output, err)
		}
		return result
	}
	for _, action := range []struct{ name, script string }{
		{"get_current_location", `const result = query_conversation_history({where:{source:"external_event",title:"user_location"},limit:1});
if (result.error) return result;
const record = result.records[0];
const place = record ? JSON.parse(record.text).payload?.place : undefined;
return {location: typeof place === "string" && place ? {place:place,updated_at:record.created_at} : null};`},
		{"is_at_home", `const result = get_current_location({}); if(result.error) return result; return {at_home:result.location != null && result.location.place === "自宅"};`},
	} {
		call("register_action", map[string]any{"name": action.name, "description": "確認用アクション", "parameters": `{"type":"object","properties":{},"required":[],"additionalProperties":false}`, "script": action.script, "ai_callable": true})
	}
	if got := call("get_current_location", map[string]any{}); got["location"] != nil {
		t.Fatalf("location=%v", got)
	}
	if got := call("is_at_home", map[string]any{}); got["at_home"] != false {
		t.Fatalf("at_home=%v", got)
	}

	for _, body := range []string{
		`{"name":"user_location","payload":{"place":"外出中"}}`,
		`{"name":"user_location","payload":{"place":"外出中"}}`,
		`{"name":"iphone_activity","payload":{"locked":false}}`,
		`{"name":"iphone_in_use","payload":{}}`,
		`{"name":"user_location","payload":{"place":"自宅"}}`,
	} {
		resp, err := local.Client().Post(local.URL+"/api/events", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusAccepted {
			t.Fatal(resp.StatusCode)
		}
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		records, _, _ := history.ConversationSnapshot()
		var eventFound, subscriberFound bool
		locationChanges := 0
		for _, record := range records {
			if record.Source == events.ExternalSource && record.Title == "iphone_activity" {
				if record.ModelShouldRespond || !record.Subscribable || record.RetainTitleOnly || !record.UserAlreadyKnows {
					t.Fatalf("invalid event flags: %#v", record)
				}
				eventFound = true
			}
			if record.Source == "set_whiteboard" && strings.Contains(record.TextRecord().Text, "端末利用を受信") {
				subscriberFound = true
			}
			if record.Source == "set_whiteboard" && strings.Contains(record.TextRecord().Text, "場所が変わった") {
				locationChanges++
			}
		}
		if eventFound && subscriberFound && locationChanges == 1 {
			break
		}
		select {
		case <-ticker.C:
		case <-requests:
			t.Fatal("unexpected brain request")
		case <-ctx.Done():
			t.Fatal("event or subscriber not saved")
		}
	}
	select {
	case <-requests:
		t.Fatal("unexpected brain request")
	case <-time.After(100 * time.Millisecond):
	}
	records, _, _ := history.ConversationSnapshot()
	changes := 0
	locationStarts, phoneStarts := 0, 0
	for _, record := range records {
		if record.Source == "schedule" {
			switch record.Title {
			case "スケジュール開始：場所の変化":
				locationStarts++
			case "スケジュール開始：端末利用":
				phoneStarts++
			}
		}
		if record.Source == "set_whiteboard" && strings.Contains(record.TextRecord().Text, "場所が変わった") {
			changes++
		}
	}
	if locationStarts != 3 || phoneStarts != 1 {
		t.Fatalf("購読条件に一致した開始回数: 場所=%d 端末=%d", locationStarts, phoneStarts)
	}
	if changes != 1 {
		t.Fatalf("初回・同一場所・別イベントを除いた発火回数=%d", changes)
	}
	got, err := reg.Handlers()["query_conversation_history"].Run(ctx, map[string]any{"where": map[string]any{"source": "external_event", "title": "user_location"}, "limit": 1})
	if err != nil {
		t.Fatal(err)
	}
	rows := got["records"].([]map[string]any)
	if len(rows) != 1 {
		t.Fatalf("rows=%#v", rows)
	}
	var event struct {
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal([]byte(rows[0]["text"].(string)), &event); err != nil || string(event.Payload) != `{"place":"自宅"}` {
		t.Fatalf("event=%#v err=%v", event, err)
	}
	location := call("get_current_location", map[string]any{})["location"].(map[string]any)
	if location["place"] != "自宅" || location["updated_at"] == nil {
		t.Fatalf("location=%v", location)
	}
	if got := call("is_at_home", map[string]any{}); got["at_home"] != true {
		t.Fatalf("at_home=%v", got)
	}
}
