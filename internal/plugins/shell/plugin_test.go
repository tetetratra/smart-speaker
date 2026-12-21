package shell

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetetratra/smart-speaker/internal/plugin"
	"github.com/tetetratra/smart-speaker/internal/resultfile"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools"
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
	runner := execution.New(map[string]tools.Handler{toolName: p.Tools()[0]})
	result := runner.Execute(turn, types.ToolRequest{Name: toolName, Arguments: json.RawMessage(`{"command":"extract synthetic document"}`)})
	var out map[string]any
	if err := json.Unmarshal(result.Output, &out); err != nil || out["status"] != "accepted" || out["task_id"] == "" {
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
		record := input
		if !input.ModelShouldRespond || !input.RetainTitleOnly || !record.External || record.Role != types.RoleBackground || record.Source != "shell" ||
			record.Metadata["context"] != `{"reply_to":"検証AI"}` || !record.TextRecord().StartedAt.Equal(result.StartedAt) {
			t.Fatalf("completion = %#v", input)
		}
		_, payload, ok := strings.Cut(record.TextRecord().Text, "\n")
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
		history, err := conversationhistory.NewStore(filepath.Join(t.TempDir(), "history.json"))
		if err != nil {
			t.Fatal(err)
		}
		start := record.TextRecord().StartedAt
		if err := history.Append(types.ConversationInput{ID: "request", Role: types.RoleUserPost, CreatedAt: start, Record: types.ConversationRecord{}}); err != nil {
			t.Fatal(err)
		}
		input.CreatedAt = start.Add(time.Second)
		if _, err := history.AppendToConversation(input); err != nil {
			t.Fatal(err)
		}
		current, _, _ := history.ConversationSnapshot()
		if len(current) != 2 || current[1].TextRecord().Text != record.TextRecord().Text || !current[1].RetainTitleOnly {
			t.Fatal("現在の会話には出力の全文と見出しだけ残す指定を保持する", current)
		}
		if err := history.Append(types.ConversationInput{ID: "next", Role: types.RoleUserPost, CreatedAt: start.Add(conversationhistory.ChunkGap + time.Minute), Record: types.ConversationRecord{}}); err != nil {
			t.Fatal(err)
		}
		past, pastCount, _ := history.ConversationSnapshot()
		if len(past) != 3 || pastCount != 2 || past[1].ID != record.ID || past[1].Title != "shell_result" ||
			past[1].TextRecord().Text != "" || !past[1].RetainTitleOnly {
			t.Fatal("過去では同じ行の見出しだけ残す", past)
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
		if input.TextRecord().Error == "" || strings.Contains(input.TextRecord().Text, large) ||
			!strings.Contains(input.TextRecord().Text, out["task_id"].(string)) {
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

func TestWaitReturnsResultWithoutCompletionNotification(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		stdout string
		stderr string
		exit   int
	}{
		{"本文", `{"stdout":"検証用の本文です。\n","stderr":"","exit_code":0}`, "検証用の本文です。\n", "", 0},
		{"本文なし", `{"stdout":"","stderr":"指定範囲は空です","exit_code":0}`, "", "指定範囲は空です", 0},
		{"実行失敗", `{"stdout":"","stderr":"python3: not found","exit_code":127}`, "", "python3: not found", 127},
	} {
		t.Run(tc.name, func(t *testing.T) {
			commands := make(chan string, 2)
			p, delivered := testPlugin(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]string
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				commands <- body["command"]
				_, _ = fmt.Fprint(w, tc.body)
			}))
			runner := execution.New(map[string]tools.Handler{toolName: p.Tools()[0]})
			result := runner.Execute(t.Context(), types.ToolRequest{Name: toolName, Arguments: json.RawMessage(`{"command":"extract synthetic fixture","wait":true}`)})
			var out map[string]any
			err := json.Unmarshal(result.Output, &out)
			if err != nil || len(out) != 3 || out["stdout"] != tc.stdout || out["stderr"] != tc.stderr || out["exit_code"] != float64(tc.exit) {
				t.Fatalf("実行結果 = %#v, %v", out, err)
			}
			if len(commands) != 1 || <-commands != "extract synthetic fixture" {
				t.Fatal("ランナーは正しいコマンドを1回だけ実行する必要があります")
			}
			select {
			case <-delivered:
				t.Fatal("待って受け取った結果を再度通知しました")
			default:
			}
		})
	}
}

func TestWaitStopsAtTurnDeadlineWithoutLaterNotification(t *testing.T) {
	closed := make(chan struct{})
	p, delivered := testPlugin(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ランナーと同じく本文を読み切ってから切断を待つ。
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
		close(closed)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	out, err := p.Tools()[0].Run(ctx, map[string]any{"command": "wait for fixture", "wait": true})
	if out != nil || err == nil || !strings.Contains(err.Error(), "待つ時間を超えました") {
		t.Fatalf("期限後に実行結果が返りました: %#v, %v", out, err)
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("呼び出し期限後も接続が閉じられていません")
	}
	select {
	case <-delivered:
		t.Fatal("実行打ち切り後に通知しました")
	default:
	}
}
