package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/wschat"
	"github.com/tetetratra/smart-speaker/internal/conversation/attachments"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	conversationapi "github.com/tetetratra/smart-speaker/internal/features/conversation"
	"github.com/tetetratra/smart-speaker/internal/features/events"
	"github.com/tetetratra/smart-speaker/internal/features/globalstate"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/participants"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/features/theme"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/features/whiteboard"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func buildHTTPServer(cfg app.Config, memoryStore *memory.Store, services runtimeServices) (*http.Server, *graph.Stage, error) {
	mux := http.NewServeMux()
	aiusage.RegisterHTTP(mux, services.Usage)
	if services.Participants != nil {
		participants.RegisterHTTP(mux, services.Participants)
		registerConversationHTTP(mux, services)
	}
	operations := screenoperation.New(services.Deliver)
	memory.RegisterHTTP(mux, memoryStore, operations)
	if services.GlobalState != nil {
		globalstate.RegisterHTTP(mux, services.GlobalState)
	}
	registerTTSAPI(mux, services.TTS)
	wakemode.RegisterHTTP(mux, services.WakeMode)
	screens := screenupdates.Config{
		Settings: plugin.ScreenSettings(services.Plugins),
		Watches:  plugin.ResourceWatches(services.Plugins),
	}
	if services.BrainActivity != nil {
		screens.Settings = append(screens.Settings, services.BrainActivity.ScreenSetting())
	}
	if services.History != nil {
		for _, target := range []whiteboard.Target{whiteboard.WhiteboardTarget, whiteboard.WidgetTarget} {
			screens.Settings = append(screens.Settings, whiteboard.NewView(services.History, target).ScreenSetting())
		}
	}
	if services.Settings != nil {
		screens.Settings = append(screens.Settings, theme.ScreenSetting(services.Settings, operations))
	}
	if services.WakeMode != nil {
		screens.Settings = append(screens.Settings, services.WakeMode.ScreenSetting(operations))
	}
	schedules.RegisterHTTP(mux, services.Schedules, operations)
	actions.RegisterHTTP(mux, services.Actions)
	events.RegisterHTTP(mux, services.Deliver)
	frontendVersion, err := registerWebUI(mux, cfg.WebDistDir)
	if err != nil {
		return nil, nil, err
	}
	plugin.RegisterHTTP(services.Plugins, mux)
	server := &http.Server{
		Addr:    cfg.WSAddr,
		Handler: mux,
	}
	chat := wschat.NewStage(mux, services.Displays, operations, frontendVersion, screens, services.ScreenCapture)
	return server, chat, nil
}

func registerConversationHTTP(mux *http.ServeMux, services runtimeServices) {
	conversationapi.RegisterHTTP(mux, &conversationapi.Service{
		Participants: services.Participants, History: services.History, Deliver: services.Deliver,
		HistoryCapacity: services.HistoryCapacity,
		PrepareImages:   func(urls []string) ([]types.PreparedConversationImage, error) { return attachments.Prepare(urls, 960) },
	})
}

func closeHTTPServer(server *http.Server) {
	if server != nil {
		_ = server.Close()
	}
}

func runHTTPServer(server *http.Server) {
	if server == nil {
		return
	}
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("http server listen error: %v", err)
		}
	}()
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("http: encode response: %v", err)
	}
}
