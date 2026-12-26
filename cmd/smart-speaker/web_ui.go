package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func registerWebUI(mux *http.ServeMux, distDir string) (string, error) {
	if distDir == "" {
		distDir = "web/dist"
	}
	absDir, err := filepath.Abs(distDir)
	if err != nil {
		log.Printf("web ui: invalid dist dir: %v", err)
		return "", nil
	}
	info, err := os.Stat(absDir)
	if err != nil || !info.IsDir() {
		log.Printf("web ui: dist dir not found: %s", absDir)
		return "", nil
	}
	indexPath := filepath.Join(absDir, "index.html")
	if info, err := os.Stat(indexPath); err != nil || info.IsDir() {
		log.Printf("web ui: index.html not found: %s", indexPath)
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(absDir, "build-info.json"))
	if err != nil {
		return "", fmt.Errorf("画面のビルド情報を読み込めません: %w", err)
	}
	var build struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(data, &build); err != nil || build.Version == "" {
		return "", fmt.Errorf("画面のビルド情報が不正です: %s", absDir)
	}
	log.Printf("web ui: serve %s", absDir)

	fileServer := http.FileServer(http.Dir(absDir))
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		cleanPath := path.Clean("/" + strings.TrimPrefix(r.URL.Path, "/"))
		if cleanPath == "/" {
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("ETag", fmt.Sprintf("%q", build.Version))
			http.ServeFile(w, r, indexPath)
			return
		}
		targetPath := filepath.Join(absDir, strings.TrimPrefix(cleanPath, "/"))
		if info, err := os.Stat(targetPath); err == nil && !info.IsDir() {
			if cleanPath == "/index.html" {
				w.Header().Set("Cache-Control", "no-cache")
				w.Header().Set("ETag", fmt.Sprintf("%q", build.Version))
			}
			// 署名済みChrome拡張も通常の静的ファイルとして配信する。
			if strings.HasPrefix(cleanPath, "/chrome-extension/") {
				switch path.Ext(cleanPath) {
				case ".crx":
					w.Header().Set("Content-Type", "application/x-chrome-extension")
				case ".xml", ".json":
					w.Header().Set("Cache-Control", "no-cache")
				}
			}
			fileServer.ServeHTTP(w, r)
			return
		}

		// assets や拡張子付きの静的ファイルは SPA フォールバックの対象外にする。
		if strings.HasPrefix(cleanPath, "/assets/") || cleanPath == "/assets" || path.Ext(cleanPath) != "" {
			http.NotFound(w, r)
			return
		}

		// SPA ルーティング向けに index.html を直接返す（URL書き換えしない）。
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", fmt.Sprintf("%q", build.Version))
		http.ServeFile(w, r, indexPath)
	}))
	return build.Version, nil
}
