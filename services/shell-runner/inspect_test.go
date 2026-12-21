package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/features/screenupdates"
	"github.com/tetetratra/smart-speaker/internal/features/theme"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/plugins/shell"
	"github.com/tetetratra/smart-speaker/internal/shellinspect"
	"github.com/tetetratra/smart-speaker/internal/types"
	"golang.org/x/sys/unix"
	"nhooyr.io/websocket"
	"nhooyr.io/websocket/wsjson"
)

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInspectorProjectsOnlyFixedLocations(t *testing.T) {
	work, home, outside := t.TempDir(), t.TempDir(), t.TempDir()
	store, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"source/sample.txt", "source/分かる.txt", "credentials/private-name", "credentials.json", ".ssh/secret-name", "source/line\nbreak"} {
		writeFixture(t, filepath.Join(work, p), "file contents never enter a tree")
	}
	writeFixture(t, filepath.Join(home, "readme.txt"), "only its name")
	writeFixture(t, filepath.Join(work, "flake.nix"), "{ description = \"検証\"; }\n")
	writeFixture(t, filepath.Join(outside, "escape.txt"), "outside secret marker")
	profile := filepath.Join(store, strings.Repeat("a", 32)+"-profile")
	writeFixture(t, filepath.Join(profile, "manifest.json"), `{"version":3,"elements":{"python3":{"active":true,"url":"simulated-private-url"},"zip":{"active":true},"disabled":{"active":false}}}`)
	for dst, src := range map[string]string{
		filepath.Join(work, "linked"):       outside,
		filepath.Join(work, "shell.nix"):    filepath.Join(outside, "escape.txt"),
		filepath.Join(home, ".nix-profile"): profile,
	} {
		if err := os.Symlink(src, dst); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Mkfifo(filepath.Join(work, "default.nix"), 0o600); err != nil {
		t.Fatal(err)
	}

	i := newInspector(work, home, store)
	got := i.snapshot(t.Context())
	if !got.Enabled || len(got.Configs) != 3 || got.Configs[0].Content != "{ description = \"検証\"; }\n" ||
		got.Configs[1].State != "unavailable" || got.Configs[2].State != "unavailable" {
		t.Fatalf("Nix 設定: %#v", got.Configs)
	}
	if got.Profile.State != "ready" || strings.Join(got.Profile.Packages, ",") != "python3,zip" {
		t.Fatalf("Nix プロファイル: %#v", got.Profile)
	}
	all, _ := json.Marshal(got)
	for _, excluded := range []string{"outside secret marker", outside, "escape.txt", "private-name", "credentials.json", "secret-name", "simulated-private-url", "file contents never", "only its name", store} {
		if strings.Contains(string(all), excluded) {
			t.Fatalf("対象外の情報を表示しました: %s", excluded)
		}
	}
	tree := got.Volumes[0].Tree
	for _, visible := range []string{"/workspace/work", "source/", "分かる.txt", "sample.txt", "linked [リンク]", "line\\nbreak"} {
		if !strings.Contains(tree, visible) {
			t.Fatalf("ツリーに見つかりません: %q\n%s", visible, tree)
		}
	}
	if strings.Contains(tree, "line\nbreak") || !strings.Contains(got.Volumes[1].Tree, "readme.txt") {
		t.Fatal(got.Volumes)
	}
	if err := os.Remove(filepath.Join(work, "shell.nix")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(outside, "escape.txt"), filepath.Join(work, "shell.nix")); err != nil {
		t.Fatal(err)
	}
	if got := i.snapshot(t.Context()).Configs[1]; got.State != "unavailable" || got.Content != "" {
		t.Fatal("別のファイルと実体を共有するNix定義を表示しました")
	}
}

func TestInspectorLimitsScansAndConfig(t *testing.T) {
	work, home, store := t.TempDir(), t.TempDir(), t.TempDir()
	writeFixture(t, filepath.Join(work, "a", "b", "c", "too-deep"), "ignored")
	for n := 0; n < treeEntries+50; n++ {
		writeFixture(t, filepath.Join(home, fmt.Sprintf("fixture-%05d", n)), "ignored")
	}
	writeFixture(t, filepath.Join(work, "flake.nix"), strings.Repeat("a", configBytes-1)+"絵")
	got := newInspector(work, home, store).snapshot(t.Context())
	if !got.Configs[0].Truncated || len(got.Configs[0].Content) != configBytes-1 || got.Configs[1].State != "missing" || got.Profile.State != "missing" {
		t.Fatal("ファイルの上限・未設定表示が反映されていません")
	}
	if !got.Volumes[0].Truncated || strings.Contains(got.Volumes[0].Tree, "too-deep") || !got.Volumes[1].Truncated || strings.Count(got.Volumes[1].Tree, "fixture-") > treeEntries {
		t.Fatal("ツリーの上限が反映されていません")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := newInspector(work, home, store).snapshot(ctx); !got.Volumes[0].Truncated || got.Configs[0].State != "unavailable" {
		t.Fatal("終了した要求で走査しました")
	}
}

func TestInspectorRefreshesForRealSyncAndAsyncShellCompletions(t *testing.T) {
	work, home, store := t.TempDir(), t.TempDir(), t.TempDir()
	d, err := os.MkdirTemp("/tmp", "sinspect-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	socket := filepath.Join(d, "socket")
	t.Setenv("SPEAKER_SHELL_SOCKET", socket)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	i := newInspector(work, home, store)
	localRunner := &http.Server{Handler: runnerWithInspector(work, i)}
	t.Cleanup(func() { _ = localRunner.Close() })
	go func() { _ = localRunner.Serve(listener) }()

	delivered := make(chan types.ConversationInput, 2)
	appContext, stopApp := context.WithCancel(t.Context())
	defer stopApp()
	p, err := shell.New(plugin.Deps{AppContext: appContext, Deliver: func(_ context.Context, input types.ConversationInput) error {
		delivered <- input
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	p.RegisterHTTP(mux)
	colors, err := theme.NewStore(filepath.Join(t.TempDir(), "theme.json"))
	if err != nil {
		t.Fatal(err)
	}
	screenupdates.RegisterWS(mux, colors, nil, plugin.ResourceWatches([]plugin.Plugin{p}))
	server := httptest.NewServer(mux)
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	get := func(path string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws/theme", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {server.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	var initial map[string]any
	if err := wsjson.Read(ctx, conn, &initial); err != nil || initial["mode"] != "light" {
		t.Fatal(initial, err)
	}
	if err := wsjson.Write(ctx, conn, map[string]string{"type": "watch_resource", "resource": "shell.status"}); err != nil {
		t.Fatal(err)
	}
	update := func() {
		t.Helper()
		var got map[string]any
		if err := wsjson.Read(ctx, conn, &got); err != nil || got["type"] != "resource_update" || got["resource"] != "shell.status" || got["available"] != true || len(got) != 3 {
			t.Fatalf("更新の合図: %v %v", got, err)
		}
	}
	status := func() shellinspect.Status {
		t.Helper()
		res := get("/api/shell/status")
		defer res.Body.Close()
		var got shellinspect.Status
		if err := json.NewDecoder(res.Body).Decode(&got); err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("状態: %d %v", res.StatusCode, err)
		}
		return got
	}
	update()
	if got := status(); got.Configs[0].State != "missing" || strings.Contains(got.Volumes[0].Tree, ".txt") {
		t.Fatal(got)
	}

	result, err := p.Tools()[0].Run(ctx, map[string]any{"command": "printf '{ }' > flake.nix; touch sync.txt", "wait": true})
	if err != nil || result["exit_code"] != 0 {
		t.Fatal(result, err)
	}
	update()
	if got := status(); got.Configs[0].Content != "{ }" || !strings.Contains(got.Volumes[0].Tree, "sync.txt") {
		t.Fatal(got)
	}
	if len(delivered) != 0 {
		t.Fatal("同期実行が会話への完了通知を追加しました")
	}

	result, err = p.Tools()[0].Run(ctx, map[string]any{"command": "touch async-failure.txt; exit 7"})
	if err != nil || result["status"] != "accepted" {
		t.Fatal(result, err)
	}
	update()
	if got := status(); !strings.Contains(got.Volumes[0].Tree, "async-failure.txt") {
		t.Fatal(got)
	}
	select {
	case done := <-delivered:
		if !strings.Contains(done.Record.Text, `"exit_code":7`) {
			t.Fatal(done)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if len(delivered) != 0 {
		t.Fatal("表示の更新が会話に余分な記録を追加しました")
	}

	notified := i.subscribe()
	if _, err := p.Tools()[0].Run(ctx, map[string]any{"command": "   "}); err == nil {
		t.Fatal("空のコマンドを受け付けました")
	}
	select {
	case <-notified:
		t.Fatal("実行していない要求の通知がありました")
	default:
	}
	res := get("/api/shell/status?path=/tmp")
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("任意パスの要求を拒否しませんでした: %d", res.StatusCode)
	}
}

func TestCancelledStartedCommandStillRefreshes(t *testing.T) {
	work := t.TempDir()
	i := newInspector(work, t.TempDir(), t.TempDir())
	before := i.subscribe()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := executeAndNotify(ctx, work, "touch started; sleep 30", i.notify)
		finished <- err
	}()
	for {
		if _, err := os.Stat(filepath.Join(work, "started")); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("実行開始を確認できませんでした")
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-finished:
		if err != context.Canceled {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("実行の終了を確認できませんでした")
	}
	select {
	case <-before:
	default:
		t.Fatal("実行済みのコマンドを中止した後も画面を更新する必要があります")
	}
}
