package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/resultfile"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func testPlugin(t *testing.T, handler http.Handler) (*Plugin, <-chan types.ConversationInput) {
	t.Helper()
	// Unix socket paths have a short length limit on some platforms.
	dir, err := os.MkdirTemp("/tmp", "ss-shell-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "exec")
	t.Setenv("SPEAKER_SHELL_SOCKET", socket)
	if handler != nil {
		l, err := net.Listen("unix", socket)
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: handler}
		t.Cleanup(func() { _ = server.Close() })
		go func() { _ = server.Serve(l) }()
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	delivered := make(chan types.ConversationInput, 1)
	p, err := New(plugin.Deps{AppContext: ctx, Deliver: func(ctx context.Context, input types.ConversationInput) error {
		select {
		case delivered <- input:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	return p, delivered
}

func TestCommandReturnsAcceptedAndCompletesAfterTurn(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	command := make(chan string, 1)
	p, delivered := testPlugin(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if r.Method != http.MethodPost || r.URL.Path != "/run" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.Error(w, "invalid request", 400)
			return
		}
		command <- body["command"]
		<-release
		_, _ = fmt.Fprint(w, `{"stdout":{"file_path":"/workspace/work/generated/example","size_bytes":21000},"stderr":"","exit_code":0}`)
	}))

	turn, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	turn = execution.WithDeliveryContext(turn, json.RawMessage(`{"reply_to":"検証AI"}`))
	out, err := p.Tools()[0].Run(turn, map[string]any{"command": "extract synthetic document"})
	if err != nil || out["status"] != "accepted" || out["task_id"] == "" {
		t.Fatalf("accepted = %#v, %v", out, err)
	}
	cancel()
	select {
	case got := <-command:
		if got != "extract synthetic document" {
			t.Fatal(got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("command failed to reach the runner after the turn ended")
	}
	// Respond via a second channel signal so cleanup can also unblock the test server.
	release <- struct{}{}
	select {
	case input := <-delivered:
		record := input.Record
		if !input.ModelShouldRespond || !record.External || record.Role != types.RoleBackground || record.Source != "shell" ||
			record.Metadata["context"] != `{"reply_to":"検証AI"}` {
			t.Fatalf("completion = %#v", input)
		}
		_, payload, ok := strings.Cut(record.Text, "\n")
		var body struct {
			TaskID string `json:"task_id"`
			Stdout struct {
				Path string `json:"file_path"`
				Size int    `json:"size_bytes"`
			} `json:"stdout"`
			Stderr   *string `json:"stderr"`
			ExitCode *int    `json:"exit_code"`
		}
		if !ok || json.Unmarshal([]byte(payload), &body) != nil || body.TaskID != out["task_id"] ||
			body.Stdout.Path != "/workspace/work/generated/example" || body.Stdout.Size != 21000 ||
			body.Stderr == nil || *body.Stderr != "" || body.ExitCode == nil || *body.ExitCode != 0 {
			t.Fatalf("completion payload = %s", payload)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("completion was not delivered")
	}
}

func TestMissingSocketAndEmptyInputDoNotAcceptCommands(t *testing.T) {
	p, delivered := testPlugin(t, nil)
	for _, cmd := range []string{" ", "echo sample"} {
		out, err := p.Tools()[0].Run(t.Context(), map[string]any{"command": cmd})
		if out != nil || err == nil {
			t.Fatalf("unexpected result %#v, %v", out, err)
		}
	}
	select {
	case got := <-delivered:
		t.Fatalf("unexpected completion: %#v", got)
	default:
	}
}

func TestInvalidRunnerOutputIsNotSmuggledIntoConversation(t *testing.T) {
	large := strings.Repeat("x", resultfile.Threshold+1)
	p, delivered := testPlugin(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"stdout": large, "stderr": "", "exit_code": 0})
	}))
	out, err := p.Tools()[0].Run(t.Context(), map[string]any{"command": "echo sample"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case input := <-delivered:
		if input.Record.Error == "" || strings.Contains(input.Record.Text, large) ||
			!strings.Contains(input.Record.Text, out["task_id"].(string)) {
			t.Fatalf("invalid completion text or error state")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("failure was not delivered")
	}
}

func TestDisabledPluginExposesNoTool(t *testing.T) {
	t.Setenv("SPEAKER_SHELL_SOCKET", "")
	p, err := New(plugin.Deps{})
	if err != nil || len(p.Tools()) != 0 {
		t.Fatalf("disabled plugin = %#v, %v", p, err)
	}
}
