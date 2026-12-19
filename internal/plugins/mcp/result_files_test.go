package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tetetratra/smart-speaker/internal/resultfile"
)

func TestLargeStructuredMCPResultThroughRemoteTool(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SPEAKER_SHELL_INPUT_DIR", dir)
	// Synthetic 18 MB binary content: the MCP client must preserve the complete
	// encoded field without putting it in the tool result sent to the model.
	binary := []byte(strings.Repeat("123456", 3_000_000))
	encoded := base64.StdEncoding.EncodeToString(binary)
	type downloadedFile struct {
		Content  string `json:"content"`
		ID       string `json:"id"`
		Title    string `json:"title"`
		MimeType string `json:"mimeType"`
	}
	server := sdk.NewServer(&sdk.Implementation{Name: "drive-fixture", Version: "1.0.0"}, nil)
	sdk.AddTool(server, &sdk.Tool{Name: "download_file_content"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, downloadedFile, error) {
		return nil, downloadedFile{Content: encoded, ID: "fixture-id", Title: "sample.pdf", MimeType: "application/pdf"}, nil
	})
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
	t.Cleanup(func() { ts.CloseClientConnections(); ts.Close() })
	p := newPlugin(t, Config{Servers: map[string]ServerConfig{"drive": {URL: ts.URL}}})
	h := toolByName(t, p, "drive__download_file_content")
	out, err := h.Run(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	value := out["result"].(string)
	if len(value) > 1024 {
		t.Fatalf("result sent to the model is too large: %d bytes", len(value))
	}
	var got struct {
		Content  resultfile.Reference `json:"content"`
		ID       string               `json:"id"`
		Title    string               `json:"title"`
		MimeType string               `json:"mimeType"`
	}
	if err := json.Unmarshal([]byte(value), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != "fixture-id" || got.Title != "sample.pdf" || got.MimeType != "application/pdf" {
		t.Fatalf("metadata = %#v", got)
	}
	assertSpilledText(t, dir, got.Content, encoded)
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("spill files = %v (%v); the text copy should not be written again", files, err)
	}
}

func TestResultTextWithFilesNestedTextJSONAndUTF8Threshold(t *testing.T) {
	dir := t.TempDir()
	inline := strings.Repeat("あ", 3333) + "x" // exactly 10,000 bytes
	long := inline + "y"
	raw, err := json.Marshal(map[string]any{"items": []any{inline, map[string]any{"body": long, "valid": true, "count": 5}}})
	if err != nil {
		t.Fatal(err)
	}
	res := &sdk.CallToolResult{Content: []sdk.Content{
		&sdk.TextContent{Text: string(raw)},
		&sdk.TextContent{Text: long},
		&sdk.TextContent{Text: "small sibling result"},
	}}
	got, err := resultTextWithFiles(res, dir)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(got, "\n")
	if len(parts) != 3 || parts[2] != "small sibling result" {
		t.Fatalf("want three preserved results, got %d", len(parts))
	}
	var nested struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal([]byte(parts[0]), &nested); err != nil {
		t.Fatal(err)
	}
	var inlineGot string
	if err := json.Unmarshal(nested.Items[0], &inlineGot); err != nil || inlineGot != inline {
		t.Fatalf("expected exactly-threshold string to remain inline")
	}
	var item struct {
		Body  resultfile.Reference `json:"body"`
		Valid bool                 `json:"valid"`
		Count int                  `json:"count"`
	}
	if err := json.Unmarshal(nested.Items[1], &item); err != nil || !item.Valid || item.Count != 5 {
		t.Fatalf("nested item = %#v (%v)", item, err)
	}
	assertSpilledText(t, dir, item.Body, long)
	var ref resultfile.Reference
	if err := json.Unmarshal([]byte(parts[1]), &ref); err != nil {
		t.Fatal(err)
	}
	assertSpilledText(t, dir, ref, long)
	if item.Body.FilePath == ref.FilePath {
		t.Fatal("distinct fields must get separate generated names")
	}
}

func assertSpilledText(t *testing.T, dir string, ref resultfile.Reference, want string) {
	t.Helper()
	if filepath.Dir(ref.FilePath) != dir || filepath.Ext(ref.FilePath) != "" || ref.SizeBytes != int64(len(want)) {
		t.Fatalf("bad file reference: %#v", ref)
	}
	contents, err := os.ReadFile(ref.FilePath)
	if err != nil || string(contents) != want {
		t.Fatalf("expected %d unchanged bytes, got %d (%v)", len(want), len(contents), err)
	}
}

func TestStructuredContentKeepsSupplementaryBlocks(t *testing.T) {
	dir := t.TempDir()
	structured := map[string]any{"kind": "report", "count": float64(5)}
	large := strings.Repeat("notes ", 1700)
	got, err := resultTextWithFiles(&sdk.CallToolResult{
		StructuredContent: structured,
		Content: []sdk.Content{
			&sdk.TextContent{Text: `{ "kind": "report", "count": 5 }`},
			&sdk.TextContent{Text: `{"kind":"notes"}`},
			&sdk.TextContent{Text: large},
			&sdk.ResourceLink{URI: "file:///example"},
		},
	}, dir)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(got, "\n")
	if len(parts) != 4 || parts[0] != `{"count":5,"kind":"report"}` || parts[1] != `{"kind":"notes"}` || !strings.Contains(parts[3], `"uri":"file:///example"`) {
		t.Fatal("expected a single structured object and all three independent content blocks")
	}
	var ref resultfile.Reference
	if err := json.Unmarshal([]byte(parts[2]), &ref); err != nil {
		t.Fatal(err)
	}
	assertSpilledText(t, dir, ref, large)
}

func TestLargeMCPToolErrorThroughRemoteTool(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SPEAKER_SHELL_INPUT_DIR", dir)
	message := strings.Repeat("error details ", 1000)
	server := sdk.NewServer(&sdk.Implementation{Name: "mcp-error-fixture", Version: "1.0.0"}, nil)
	sdk.AddTool(server, &sdk.Tool{Name: "fail"}, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
		return &sdk.CallToolResult{
			IsError: true,
			Content: []sdk.Content{&sdk.TextContent{Text: message}},
		}, nil, nil
	})
	ts := httptest.NewServer(sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
	t.Cleanup(func() { ts.CloseClientConnections(); ts.Close() })
	p := newPlugin(t, Config{Servers: map[string]ServerConfig{"remote": {URL: ts.URL}}})
	got, err := toolByName(t, p, "remote__fail").Run(t.Context(), nil)
	if got != nil || err == nil || len(err.Error()) > 512 {
		t.Fatal("expected only an error with compact file metadata")
	}
	_, suffix, ok := strings.Cut(err.Error(), "失敗しました: ")
	if !ok {
		t.Fatal(err)
	}
	var ref resultfile.Reference
	if err := json.Unmarshal([]byte(suffix), &ref); err != nil {
		t.Fatal(err)
	}
	assertSpilledText(t, dir, ref, message)
}

func TestNativeMCPContentSpillsWireBase64(t *testing.T) {
	dir := t.TempDir()
	binary := []byte(strings.Repeat("sample", 2000))
	encoded := base64.StdEncoding.EncodeToString(binary)
	got, err := resultTextWithFiles(&sdk.CallToolResult{
		Content: []sdk.Content{
			&sdk.ImageContent{MIMEType: "image/png", Data: binary},
			&sdk.AudioContent{MIMEType: "audio/wav", Data: binary},
			&sdk.EmbeddedResource{Resource: &sdk.ResourceContents{
				URI: "resource://synthetic-pdf", MIMEType: "application/pdf", Blob: binary,
			}},
			&sdk.ResourceLink{URI: "resource://link-only", Name: "sample", Description: "not fetched"},
		},
	}, dir)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(got, "\n")
	if len(parts) != 4 {
		t.Fatalf("want four results, got %d", len(parts))
	}
	for i, mime := range []string{"image/png", "audio/wav"} {
		var media struct {
			MIMEType string               `json:"mimeType"`
			Data     resultfile.Reference `json:"data"`
		}
		if err := json.Unmarshal([]byte(parts[i]), &media); err != nil || media.MIMEType != mime {
			t.Fatalf("media %d = %#v (%v)", i, media, err)
		}
		assertSpilledText(t, dir, media.Data, encoded)
	}
	var resource struct {
		Resource struct {
			URI      string               `json:"uri"`
			MIMEType string               `json:"mimeType"`
			Blob     resultfile.Reference `json:"blob"`
		} `json:"resource"`
	}
	if err := json.Unmarshal([]byte(parts[2]), &resource); err != nil || resource.Resource.MIMEType != "application/pdf" || resource.Resource.URI != "resource://synthetic-pdf" {
		t.Fatalf("embedded resource = %#v (%v)", resource, err)
	}
	assertSpilledText(t, dir, resource.Resource.Blob, encoded)
	if !strings.Contains(parts[3], "not fetched") || !strings.Contains(parts[3], "resource://link-only") {
		t.Fatalf("resource link metadata was not preserved: %s", parts[3])
	}
}

// 外部サービスが保存したファイルは結果データではなく参照として受け取る。
// MCP クライアントはパスを読み直さず、作業用のコピーも作らない。
func TestExternalArtifactReferenceIsPassedThrough(t *testing.T) {
	dir := t.TempDir()
	out, err := resultTextWithFiles(&sdk.CallToolResult{StructuredContent: map[string]any{
		"file_path":  "/workspace/artifacts/reference.bin",
		"size_bytes": float64(24 << 20),
	}}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if out != `{"file_path":"/workspace/artifacts/reference.bin","size_bytes":25165824}` {
		t.Fatalf("ファイルへの参照が変わりました: %s", out)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatal("参照済みのファイルを MCP クライアントが再保存しました")
	}
}
