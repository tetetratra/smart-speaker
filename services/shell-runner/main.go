// shell-runner runs inside the isolated workspace, never in the speaker process.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/tetetratra/smart-speaker/internal/resultfile"
)

// Keep RAM use independent of output size. Delete temporary files when the
// result fits inline; otherwise the exact bytes stay available for later calls.
func outputValue(f *os.File) (any, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	ref := resultfile.Reference{FilePath: f.Name(), SizeBytes: info.Size()}
	if info.Size() > resultfile.Threshold {
		return ref, nil
	}
	data := make([]byte, info.Size())
	if _, err := f.ReadAt(data, 0); err != nil && err != io.EOF {
		return nil, err
	}
	if !utf8.Valid(data) {
		return ref, nil
	}
	return string(data), nil
}

type result struct {
	Stdout   any `json:"stdout"`
	Stderr   any `json:"stderr"`
	ExitCode int `json:"exit_code"`
}

func execute(ctx context.Context, work, command string) (result, error) {
	return executeAndNotify(ctx, work, command, nil)
}

func executeAndNotify(ctx context.Context, work, command string, notify func()) (result, error) {
	ran := false
	defer func() {
		if ran && notify != nil {
			notify()
		}
	}()
	dir := filepath.Join(work, "generated")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return result{}, err
	}
	out, err := os.CreateTemp(dir, "out-")
	if err != nil {
		return result{}, err
	}
	defer out.Close()
	keepOut := false
	defer func() {
		if !keepOut {
			_ = os.Remove(out.Name())
		}
	}()
	stderr, err := os.CreateTemp(dir, "err-")
	if err != nil {
		return result{}, err
	}
	defer stderr.Close()
	keepErr := false
	defer func() {
		if !keepErr {
			_ = os.Remove(stderr.Name())
		}
	}()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Dir = work
	cmd.Stdout = out
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	err = cmd.Run()
	ran = cmd.ProcessState != nil
	if ctx.Err() != nil {
		return result{}, ctx.Err()
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return result{}, err
	}
	stdout, err := outputValue(out)
	if err != nil {
		return result{}, err
	}
	stdErr, err := outputValue(stderr)
	if err != nil {
		return result{}, err
	}
	_, inlineOut := stdout.(string)
	_, inlineErr := stdErr.(string)
	keepOut = !inlineOut
	keepErr = !inlineErr
	return result{stdout, stdErr, cmd.ProcessState.ExitCode()}, nil
}

func runner(work string) http.Handler {
	return runnerWithInspector(work, newInspector("/workspace/work", "/workspace/home", "/nix/store"))
}

func runnerWithInspector(work string, inspect *inspector) http.Handler {
	mux := http.NewServeMux()
	inspect.register(mux)
	slots := make(chan struct{}, 4)
	mux.HandleFunc("POST /run", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Command string `json:"command"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		if err := decoder.Decode(&req); err != nil || strings.TrimSpace(req.Command) == "" || decoder.Decode(&struct{}{}) != io.EOF {
			http.Error(w, "invalid command", http.StatusBadRequest)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "runner is busy", http.StatusTooManyRequests)
			return
		}
		result, err := executeAndNotify(r.Context(), work, req.Command, inspect.notify)
		if err != nil {
			http.Error(w, "command could not run", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	})
	return mux
}

func serve(socket, work string) error {
	if !filepath.IsAbs(work) || !filepath.IsAbs(socket) {
		return fmt.Errorf("workspace and socket must be absolute paths")
	}
	if err := os.MkdirAll(work, 0700); err != nil {
		return err
	}
	if fi, err := os.Lstat(socket); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("expected a Unix socket at %s", socket)
		}
		if err := os.Remove(socket); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer l.Close()
	if err := os.Chmod(socket, 0660); err != nil {
		return err
	}
	server := http.Server{Handler: runner(work), ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	return server.Serve(l)
}
func main() {
	socket := os.Getenv("SHELL_SOCKET")
	if socket == "" {
		socket = "/run/speaker-shell/run.sock"
	}
	work := os.Getenv("SHELL_WORK_DIR")
	if work == "" {
		work = "/workspace/work"
	}
	log.Fatal(serve(socket, work))
}
