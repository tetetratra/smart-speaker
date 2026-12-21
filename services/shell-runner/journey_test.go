package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tetetratra/smart-speaker/internal/plugin"
	drivemcp "github.com/tetetratra/smart-speaker/internal/plugins/mcp"
	"github.com/tetetratra/smart-speaker/internal/plugins/shell"
	"github.com/tetetratra/smart-speaker/internal/resultfile"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// The fixture uses uncompressed ASCII PDF streams so the expected chapter is
// auditable; padding is legal PDF whitespace, not a checked-in book or key.
func chapterPDF() []byte {
	var doc bytes.Buffer
	doc.WriteString("%PDF-1.4\n")
	doc.Write(bytes.Repeat([]byte(" "), 18_000))
	offsets := []int{0}
	obj := func(s string) {
		offsets = append(offsets, doc.Len())
		fmt.Fprintf(&doc, "%d 0 obj\n%s\nendobj\n", len(offsets)-1, s)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Count 3 /Kids [4 0 R 6 0 R 8 0 R] >>")
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i := 1; i <= 3; i++ {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 300 300] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 3+2*i))
		s := fmt.Sprintf("BT /F1 12 Tf 20 90 Td (Chapter %d: sample page %d.) Tj ET\n", i, i)
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(s), s))
	}
	start := doc.Len()
	fmt.Fprintf(&doc, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, x := range offsets[1:] {
		fmt.Fprintf(&doc, "%010d 00000 n \n", x)
	}
	fmt.Fprintf(&doc, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), start)
	return doc.Bytes()
}

func TestDownloadedChapterReachesConversation(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext not installed")
	}
	inputs := t.TempDir()
	work := t.TempDir()
	t.Setenv("SPEAKER_SHELL_INPUT_DIR", inputs)
	d, err := os.MkdirTemp("/tmp", "chapter-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	sock := filepath.Join(d, "socket")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	runnerServer := &http.Server{Handler: runner(work)}
	go runnerServer.Serve(l)
	t.Cleanup(func() { runnerServer.Close() })
	t.Setenv("SPEAKER_SHELL_SOCKET", sock)
	s := sdk.NewServer(&sdk.Implementation{Name: "fixture", Version: "1"}, nil)
	type downloaded struct {
		Content  string `json:"content"`
		MimeType string `json:"mimeType"`
	}
	sdk.AddTool(s, &sdk.Tool{Name: "download_file_content"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, downloaded, error) {
		return nil, downloaded{base64.StdEncoding.EncodeToString(chapterPDF()), "application/pdf"}, nil
	})
	remote := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, nil))
	t.Cleanup(func() { remote.CloseClientConnections(); remote.Close() })
	delivered := make(chan types.ConversationInput, 1)
	deps := plugin.Deps{AppContext: t.Context(), DataDir: t.TempDir(), Config: func(_ string, c any) error {
		*c.(*drivemcp.Config) = drivemcp.Config{Servers: map[string]drivemcp.ServerConfig{"drive": {URL: remote.URL}}}
		return nil
	}, Deliver: func(_ context.Context, in types.ConversationInput) error { delivered <- in; return nil }}
	m, err := drivemcp.New(deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Tools()) != 1 {
		t.Fatal("sample download tool missing")
	}
	download, err := m.Tools()[0].Run(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var response struct {
		Content resultfile.Reference `json:"content"`
	}
	if err := json.Unmarshal([]byte(download["result"].(string)), &response); err != nil || filepath.Dir(response.Content.FilePath) != inputs {
		t.Fatal("expected spill reference", err)
	}
	p, err := shell.New(deps)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SYNTHETIC_BOOK_INPUT", response.Content.FilePath)
	// Production runs this shell in the dedicated container. Here both sides
	// share only our test directories and these literal fixture commands.
	// openssl base64 -d -A accepts unwrapped Base64 on GNU and BSD platforms.
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl not installed")
	}
	accepted, err := p.Tools()[0].Run(t.Context(), map[string]any{"command": `openssl base64 -d -A -in "$SYNTHETIC_BOOK_INPUT" -out book.pdf && pdftotext -f 3 -l 3 book.pdf -`})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-delivered:
		_, body, _ := strings.Cut(msg.TextRecord().Text, "\n")
		var done struct {
			ID       string `json:"task_id"`
			Stdout   string `json:"stdout"`
			ExitCode *int   `json:"exit_code"`
		}
		if json.Unmarshal([]byte(body), &done) != nil || accepted["task_id"] != done.ID || !msg.ModelShouldRespond || done.ExitCode == nil || *done.ExitCode != 0 || strings.TrimSpace(done.Stdout) != "Chapter 3: sample page 3." {
			t.Fatalf("unexpected completion: %s", body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("completion not delivered")
	}
}
