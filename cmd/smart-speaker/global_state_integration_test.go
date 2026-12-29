package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/globalstate"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// 既存の頭脳AI実行器・アクションHTTP実行・画面一覧を通じて同じ永続Storeを利用する。
func TestGlobalStateSharedAcrossToolsActionsAndHTTP(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	newServices := func() runtimeServices {
		state, err := globalstate.NewStore(path)
		if err != nil {
			t.Fatal(err)
		}
		actionsStore, err := actions.New(filepath.Join(dir, "actions.json"))
		if err != nil {
			t.Fatal(err)
		}
		s := runtimeServices{GlobalState: state, Actions: &actions.Runtime{Store: actionsStore, Deliver: func(context.Context, types.ConversationInput) error { return nil }}}
		s.Tools = buildToolRegistry(nil, s)
		return s
	}
	s := newServices()
	exec := execution.NewDynamic(s.Tools.AIHandlers)
	call := func(name, args string) map[string]any {
		t.Helper()
		output := exec.Execute(t.Context(), types.ToolRequest{Name: name, Arguments: json.RawMessage(args)})
		var result map[string]any
		if err := json.Unmarshal(output.Output, &result); err != nil || result["error"] != nil {
			t.Fatal(name, result, err)
		}
		return result
	}
	if result := call("set_global_state", `{"key":"location","value":{"place":"自宅"}}`); result["changed"] != true {
		t.Fatal(result)
	}
	a, err := s.Actions.Store.Save("", actions.Spec{Name: "state_fixture", Description: "確認用", Parameters: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`), Script: `return set_global_state({key:"location",value:{place:"外出中"}});`})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	actions.RegisterHTTP(mux, s.Actions)
	globalstate.RegisterHTTP(mux, s.GlobalState)
	run := func(method, url, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, url, strings.NewReader(body)))
		return w
	}
	response := run("POST", "/api/actions/"+a.ID+"/execute", `{}`)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"changed":true`) {
		t.Fatal(response.Code, response.Body.String())
	}
	response = run("POST", "/api/actions/"+a.ID+"/execute", `{}`)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"changed":false`) {
		t.Fatal(response.Code, response.Body.String())
	}
	response = run("GET", "/api/global-states", "")
	if response.Code != 200 || !strings.Contains(response.Body.String(), "外出中") {
		t.Fatal(response.Code, response.Body.String())
	}
	if response = run("POST", "/api/global-states", `{}`); response.Code != 405 {
		t.Fatal(response.Code)
	}
	// 再起動時に同じデータを読み直し、実際のHTTPサーバー配線を使用する。
	s = newServices()
	server, stage, err := buildHTTPServer(app.Config{WebDistDir: t.TempDir()}, nil, s)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	mux = server.Handler.(*http.ServeMux)
	response = run("GET", "/api/global-states", "")
	if response.Code != 200 || !strings.Contains(response.Body.String(), "外出中") {
		t.Fatal(response.Code, response.Body.String())
	}
	response = run("POST", "/api/actions/builtin:delete_global_state/execute", `{"key":"location"}`)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"deleted":true`) {
		t.Fatal(response.Code, response.Body.String())
	}
	response = run("GET", "/api/global-states", "")
	if response.Code != 200 || strings.TrimSpace(response.Body.String()) != `{"states":[]}` {
		t.Fatal(response.Code, response.Body.String())
	}
}
