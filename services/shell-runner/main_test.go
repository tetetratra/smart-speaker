package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/tetetratra/smart-speaker/internal/resultfile"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunAndReadOutputs(t *testing.T) {
	work := t.TempDir()
	for _, tt := range []struct {
		command string
		exit    int
		size    int
		inline  bool
	}{
		{"printf short", 0, 5, true},
		{"head -c 10000 /dev/zero | tr '\\000' x; exit 3", 3, 10000, true},
		{"head -c 10001 /dev/zero | tr '\\000' x", 0, 10001, false},
		{"printf '\\377'", 0, 1, false},
	} {
		r, err := execute(context.Background(), work, tt.command)
		if err != nil || r.ExitCode != tt.exit {
			t.Fatalf("%s: %+v, %v", tt.command, r, err)
		}
		if r.Stderr != "" {
			t.Fatal(r.Stderr)
		}
		if s, ok := r.Stdout.(string); ok {
			if !tt.inline || len(s) != tt.size {
				t.Fatalf("inline %d bytes", len(s))
			}
		} else {
			ref := r.Stdout.(resultfile.Reference)
			if tt.inline || int(ref.SizeBytes) != tt.size || filepath.Dir(ref.FilePath) != filepath.Join(work, "generated") {
				t.Fatal(ref)
			}
			data, err := os.ReadFile(ref.FilePath)
			if err != nil || len(data) != tt.size {
				t.Fatal(err, len(data))
			}
		}
	}
}
func TestRequestAndExitStatus(t *testing.T) {
	srv := httptest.NewServer(runner(t.TempDir()))
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/run", "application/json", strings.NewReader(`{"command":"printf note >&2; exit 7"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var r result
	if err := json.Unmarshal(raw, &r); err != nil || resp.StatusCode != 200 || r.ExitCode != 7 || r.Stderr != "note" || r.Stdout != "" {
		t.Fatal(string(raw), err)
	}
}
func TestShortOutputRemovesTemporaryFiles(t *testing.T) {
	d := t.TempDir()
	r, err := execute(context.Background(), d, "printf ordinary")
	if err != nil || r.Stdout != "ordinary" {
		t.Fatal(r, err)
	}
	entries, err := os.ReadDir(filepath.Join(d, "generated"))
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}
func TestLargeStderr(t *testing.T) {
	d := t.TempDir()
	r, err := execute(context.Background(), d, "head -c 12000 /dev/zero >&2")
	if err != nil {
		t.Fatal(err)
	}
	ref := r.Stderr.(resultfile.Reference)
	got, err := os.ReadFile(ref.FilePath)
	if err != nil || !bytes.Equal(got, make([]byte, 12000)) {
		t.Fatal(ref, err)
	}
}
