package switchbot

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/screenoperation"
)

type switchBotSceneClient interface {
	ListScenes(context.Context) ([]Scene, error)
	ExecuteScene(context.Context, string) (map[string]any, error)
}

type switchBotSceneListResponse struct {
	Scenes []switchBotSceneListItem `json:"scenes"`
}

type switchBotSceneListItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type switchBotSceneExecuteResponse struct {
	Result map[string]any `json:"result"`
}

func registerSwitchBotSceneAPI(mux *http.ServeMux, client switchBotSceneClient, scenes []Scene, operations screenoperation.Recorder) {
	mux.HandleFunc("/api/switchbot/scenes", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		handleSwitchBotSceneList(w, r, client)
	})
	mux.HandleFunc("/api/switchbot/scenes/", func(w http.ResponseWriter, r *http.Request) {
		sceneID := strings.TrimPrefix(path.Clean(r.URL.Path), "/api/switchbot/scenes/")
		sceneID = strings.TrimSuffix(sceneID, "/execute")
		if sceneID == "." || sceneID == "" || !strings.HasSuffix(path.Clean(r.URL.Path), "/execute") {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := sceneID
		for _, scene := range scenes {
			if scene.SceneID == sceneID {
				name = scene.SceneName
				break
			}
		}
		handleSwitchBotSceneExecute(w, r, client, sceneID, name, operations)
	})
}

func handleSwitchBotSceneList(w http.ResponseWriter, r *http.Request, client switchBotSceneClient) {
	if client == nil {
		http.Error(w, "switchbot is unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	scenes, err := client.ListScenes(ctx)
	if err != nil {
		http.Error(w, "failed to list switchbot scenes", http.StatusBadGateway)
		return
	}
	items := make([]switchBotSceneListItem, 0, len(scenes))
	for _, scene := range scenes {
		sceneID := strings.TrimSpace(scene.SceneID)
		sceneName := strings.TrimSpace(scene.SceneName)
		if sceneID == "" || sceneName == "" {
			continue
		}
		items = append(items, switchBotSceneListItem{ID: sceneID, Name: sceneName})
	}
	writeJSON(w, http.StatusOK, switchBotSceneListResponse{Scenes: items})
}

func handleSwitchBotSceneExecute(w http.ResponseWriter, r *http.Request, client switchBotSceneClient, sceneID, name string, operations screenoperation.Recorder) {
	if client == nil {
		http.Error(w, "switchbot is unavailable", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	result, err := client.ExecuteScene(ctx, sceneID)
	if err != nil {
		http.Error(w, "failed to execute switchbot scene", http.StatusBadGateway)
		return
	}
	operations.Record(r.Context(), "家電シーン実行", fmt.Sprintf("SwitchBotのシーン%q（ID: %s）を実行した。", name, sceneID))
	writeJSON(w, http.StatusOK, switchBotSceneExecuteResponse{Result: result})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("switchbot: 応答を書き出せません: %v", err)
	}
}
