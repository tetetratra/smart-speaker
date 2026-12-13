package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/tetetratra/smart-speaker/internal/app"
	"github.com/tetetratra/smart-speaker/internal/components/wschat"
	"github.com/tetetratra/smart-speaker/internal/features/actions"
	conversationapi "github.com/tetetratra/smart-speaker/internal/features/conversation"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/navigation"
	"github.com/tetetratra/smart-speaker/internal/features/participants"
	"github.com/tetetratra/smart-speaker/internal/features/schedules"
	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
	"github.com/tetetratra/smart-speaker/internal/features/theme"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/plugin"
)

func buildHTTPServer(cfg app.Config, memoryStore *memory.Store, services runtimeServices) (*http.Server, *graph.Stage, error) {
	mux := http.NewServeMux()
	if services.Participants != nil {
		participants.RegisterHTTP(mux, services.Participants)
		conversationapi.RegisterHTTP(mux, &conversationapi.Service{Participants: services.Participants, History: services.History, Deliver: services.Deliver})
	}
	operations := screenoperation.New(services.Deliver)
	navigation.RegisterHTTP(mux, operations)
	memory.RegisterHTTP(mux, memoryStore, operations)
	registerTTSAPI(mux, services.TTS)
	wakemode.RegisterHTTP(mux, services.WakeMode)
	wschat.RegisterWakeMode(mux, services.WakeMode, operations)
	theme.RegisterWS(mux, services.Theme, operations)
	schedules.RegisterHTTP(mux, services.Schedules, operations)
	actions.RegisterHTTP(mux, services.Actions)
	registerWebUI(mux, cfg.WebDistDir)
	plugin.RegisterHTTP(services.Plugins, mux)
	server := &http.Server{
		Addr:    cfg.WSAddr,
		Handler: mux,
	}
	chat := wschat.NewStage(mux, services.Displays, operations)
	return server, chat, nil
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
