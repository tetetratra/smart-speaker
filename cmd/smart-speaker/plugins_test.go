package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/plugins/userlocation"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// main で組み込んだプラグインのツール・HTTP・購読できる記録が、本体に届く。
func TestPluginsAreWiredIntoApp(t *testing.T) {
	var delivered []types.ConversationInput
	plugins, err := buildPlugins(plugin.Deps{Deliver: func(_ context.Context, input types.ConversationInput) error {
		delivered = append(delivered, input)
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	services := runtimeServices{Plugins: plugins}
	cfg := app.Config{WebDistDir: t.TempDir()}

	reg := buildToolRegistry(nil, services)
	definitions, handlers := reg.Definitions(), reg.Handlers()
	found := false
	for _, definition := range definitions {
		if definition.(map[string]any)["name"] == "get_current_location" {
			found = true
		}
	}
	if !found || handlers["get_current_location"] == nil {
		t.Fatal("現在地のツールが登録されていません")
	}
	if handlers["set_playback_volume"] == nil {
		t.Fatal("再生音量のツールが登録されていません")
	}

	server, chat, err := buildHTTPServer(cfg, nil, services)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeHTTPServer(server); closeStages(chat) })
	rec := httptest.NewRecorder()
	server.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/location", strings.NewReader(`{"place":"自宅"}`)))
	if rec.Code != http.StatusOK || len(delivered) != 1 || delivered[0].Record.Source != userlocation.Source {
		t.Fatalf("位置情報APIが本体の Deliver に届いていません: status=%d delivered=%#v", rec.Code, delivered)
	}

	if _, ok := plugin.Sources(services.Plugins)[userlocation.Source]; !ok {
		t.Fatalf("%s が購読できる記録にありません", userlocation.Source)
	}
}

func TestShellPluginOnlyRegisteredWithSocket(t *testing.T) {
	deps := plugin.Deps{AppContext: t.Context(), Deliver: func(context.Context, types.ConversationInput) error { return nil }}
	for _, tc := range []struct {
		socket     string
		registered bool
	}{
		{"", false},
		{"/run/speaker-shell/run.sock", true},
	} {
		t.Setenv("SPEAKER_SHELL_SOCKET", tc.socket)
		plugins, err := buildPlugins(deps)
		if err != nil {
			t.Fatal(err)
		}
		reg := buildToolRegistry(nil, runtimeServices{Plugins: plugins})
		found := false
		for _, definition := range reg.Definitions() {
			if definition.(map[string]any)["name"] == "run_shell" {
				found = true
			}
		}
		if found != tc.registered || (reg.AIHandlers()["run_shell"] != nil) != tc.registered {
			t.Fatalf("unexpected registration: socket = %q, registered = %v", tc.socket, found)
		}
	}
}
