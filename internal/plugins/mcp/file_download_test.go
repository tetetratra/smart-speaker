package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFileDownloadRequiresExplicitOAuthConfiguration(t *testing.T) {
	cfg := ServerConfig{URL: "https://mcp.example.com", FileDownload: &FileDownloadConfig{
		Command: "/opt/files-cli", Args: []string{"get", "--id={file_id}", "{destination}"},
		AccessTokenEnv: "FILES_TOKEN", MaxBytes: 64 << 20,
	}}
	if err := cfg.validate("files"); err == nil {
		t.Fatal("accepted a download without OAuth")
	}
	cfg.OAuth = &OAuthConfig{}
	if err := cfg.validate("files"); err != nil {
		t.Fatal(err)
	}
	base := *cfg.FileDownload
	for name, edit := range map[string]func(*FileDownloadConfig){
		"search path":   func(c *FileDownloadConfig) { c.Command = "files-cli" },
		"missing":       func(c *FileDownloadConfig) { c.Args = []string{"get", "{file_id}"} },
		"duplicates":    func(c *FileDownloadConfig) { c.Args = append(c.Args, "{file_id}") },
		"template tail": func(c *FileDownloadConfig) { c.Args = append(c.Args, "--id={file_id}/extra") },
		"token flag":    func(c *FileDownloadConfig) { c.Args = append(c.Args, "--token={token}") },
		"loader env":    func(c *FileDownloadConfig) { c.AccessTokenEnv = "LD_PRELOAD" },
		"unlimited":     func(c *FileDownloadConfig) { c.MaxBytes = 0 },
		"too large":     func(c *FileDownloadConfig) { c.MaxBytes = maxDownloadBytes + 1 },
	} {
		t.Run(name, func(t *testing.T) {
			c := base
			edit(&c)
			if err := c.validate(); err == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
}

func TestFileDownloadOnlyAcceptsOpaqueIDAndOneTransfer(t *testing.T) {
	// Invalid arguments and concurrent requests must stop before token retrieval.
	h := &fileDownloadTool{server: &server{}, active: make(chan struct{}, 1)}
	h.active <- struct{}{}
	for _, args := range []map[string]any{
		{"file_id": "https://files.example.com/id"},
		{"file_id": "../id"},
		{"file_id": "-option"},
		{"file_id": "file-id", "destination": "/tmp/path"},
		{"file_id": "file-id", "command": "other"},
		{"file_id": strings.Repeat("a", 257)},
	} {
		if _, err := h.Run(context.Background(), args); err == nil || !strings.Contains(err.Error(), "ファイル ID") {
			t.Fatalf("accepted an invalid request: %v", err)
		}
	}
	if _, err := h.Run(context.Background(), map[string]any{"file_id": "file-id"}); err == nil || !strings.Contains(err.Error(), "取得中") {
		t.Fatalf("accepted a concurrent download: %v", err)
	}
}

func TestFileDownloadDoesNotPublishFailedOrIncompleteFiles(t *testing.T) {
	for name, makeOutput := range map[string]func(string) error{
		"failed": func(dest string) error {
			_ = os.WriteFile(dest, []byte("partial"), 0o600)
			return context.Canceled
		},
		"empty":    func(dest string) error { return os.WriteFile(dest, nil, 0o600) },
		"oversize": func(dest string) error { return os.WriteFile(dest, make([]byte, 33), 0o600) },
		"symlink":  func(dest string) error { return os.Symlink("unrelated", dest) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			h := &fileDownloadTool{
				server: &server{cfg: ServerConfig{FileDownload: &FileDownloadConfig{MaxBytes: 32}}},
				dir:    dir,
				execute: func(_ context.Context, _ FileDownloadConfig, _, dest, _ string) error {
					return makeOutput(dest)
				},
			}
			if _, err := h.download(context.Background(), "file-id", "token"); err == nil {
				t.Fatal("unexpected successful download")
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) > 0 {
				t.Fatalf("outputs = %v, err = %v", entries, err)
			}
		})
	}
}

func TestFileDownloadCleanupAfterRestart(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, ".partial-test")
	if err := os.Mkdir(stage, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, name := range []string{"file-old", "file-new", "unrelated"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("dummy"), 0o600); err != nil {
			t.Fatal(err)
		}
		if name != "file-new" {
			then := now.Add(-2 * fileDownloadTTL)
			if err := os.Chtimes(p, then, then); err != nil {
				t.Fatal(err)
			}
		}
	}
	resumeFileDownloadCleanup(dir, now)
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 || entries[0].Name() != "file-new" || entries[1].Name() != "unrelated" {
		t.Fatalf("outputs = %v, err = %v", entries, err)
	}
}

func TestOAuthFileDownloadTool(t *testing.T) {
	if info, err := os.Stat(fileSizeLimiter); err != nil || info.Mode()&0o111 == 0 {
		t.Skip("Linux prlimit is required for the file download")
	}
	f := newFakeAuthServer(t)
	t.Setenv("SPEAKER_SHELL_INPUT_DIR", t.TempDir())
	t.Setenv("UNRELATED_TEST_SECRET", "should-not-be-in-the-child")
	exe := filepath.Join(t.TempDir(), "test-provider")
	// 本番と同じ prlimit/exec を通す。バイナリはテスト用のゼロで埋める。
	const fixture = `#!/bin/sh
set -eu
[ "${FILES_TOKEN:-}" = access-2 ]
[ -z "${UNRELATED_TEST_SECRET:-}" ]
[ "$PWD" = "$HOME" ] && [ "$HOME" = "$XDG_CONFIG_HOME" ]
case "$1" in
  --id=file-ok) size=22850208 ;;
  --id=file-too-large) size=40000000 ;;
  *) echo "$FILES_TOKEN" >&2; exit 4 ;;
esac
exec dd if=/dev/zero of="$2" bs="$size" count=1
`
	if err := os.WriteFile(exe, []byte(fixture), 0o700); err != nil {
		t.Fatal(err)
	}
	const fixtureBytes = 22_850_208
	cfg := Config{Servers: map[string]ServerConfig{
		"files": {
			URL: f.URL + "/mcp", OAuth: &OAuthConfig{Scopes: []string{"read"}}, AllowedTools: []string{"echo"},
			FileDownload: &FileDownloadConfig{Command: exe, Args: []string{"--id={file_id}", "{destination}"}, AccessTokenEnv: "FILES_TOKEN", MaxBytes: 32 << 20},
		},
	}}
	p := newPlugin(t, cfg)
	if len(p.Tools()) != 0 {
		t.Fatal("file tool must not appear before authorization")
	}
	mux := http.NewServeMux()
	p.RegisterHTTP(mux)
	start := httptest.NewRecorder()
	mux.ServeHTTP(start, httptest.NewRequest(http.MethodGet, "/oauth/mcp/start?server=files", nil))
	location, err := url.Parse(start.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	state := url.QueryEscape(location.Query().Get("state"))
	done := httptest.NewRecorder()
	mux.ServeHTTP(done, httptest.NewRequest(http.MethodGet, "/oauth/mcp/callback?code=the-code&state="+state, nil))
	if done.Code != http.StatusSeeOther {
		t.Fatalf("authorization callback status = %d", done.Code)
	}
	if got := strings.Join(toolNames(p), ","); got != "files__echo,files__fetch_file" {
		t.Fatalf("tools = %s", got)
	}
	h := toolByName(t, p, "files__fetch_file")
	out, err := h.Run(context.Background(), map[string]any{"file_id": "file-ok"})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := json.Marshal(out); err != nil || len(data) > 512 || out["size_bytes"] != int64(fixtureBytes) {
		t.Fatalf("expected a small reference, bytes = %d, err = %v", len(data), err)
	}
	file, err := os.Open(out["file_path"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Mode().Perm() != 0o644 {
		t.Fatalf("file info = %v, err = %v", info, err)
	}
	check := sha256.New()
	n, err := io.Copy(check, file)
	if err != nil || n != fixtureBytes || !bytes.Equal(check.Sum(nil), zerosSHA(fixtureBytes)) {
		t.Fatalf("reference does not preserve the downloaded bytes: n=%d err=%v", n, err)
	}
	if _, err := h.Run(context.Background(), map[string]any{"file_id": "file-too-large"}); err == nil || !strings.Contains(err.Error(), "上限") {
		t.Fatalf("oversize should stop in the process: %v", err)
	}
	if _, err := h.Run(context.Background(), map[string]any{"file_id": "file-failed"}); err == nil || strings.Contains(err.Error(), "access-2") {
		t.Fatalf("failure must not expose command output: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(file.Name()))
	if err != nil || len(entries) != 1 {
		t.Fatalf("leftover incomplete files = %v, err=%v", entries, err)
	}
}

func zerosSHA(n int) []byte {
	h := sha256.New()
	var block [64 * 1024]byte
	for n > 0 {
		size := min(n, len(block))
		_, _ = h.Write(block[:size])
		n -= size
	}
	return h.Sum(nil)
}
