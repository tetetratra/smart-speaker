package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tetetratra/smart-speaker/internal/resultfile"
)

// resultTextWithFiles applies the workspace limit per value, before flattening
// the result. Drop the backward-compatible JSON copy, not other content blocks.
func resultTextWithFiles(result *sdk.CallToolResult, dir string) (string, error) {
	values := make([]any, 0, len(result.Content)+1)
	if result.StructuredContent != nil {
		values = append(values, result.StructuredContent)
	}
	for _, content := range result.Content {
		text, ok := content.(*sdk.TextContent)
		if !ok {
			// Marshal native content with the SDK's wire format: binary data is
			// Base64 text to the MCP client and follows the same per-field limit.
			data, err := json.Marshal(content)
			if err != nil {
				return "", err
			}
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.UseNumber()
			var decoded any
			if err := decoder.Decode(&decoded); err != nil {
				return "", err
			}
			values = append(values, decoded)
			continue
		}
		part := text.Text
		trimmed := strings.TrimSpace(part)
		if trimmed != "" && (len(part) > resultfile.Threshold || result.StructuredContent != nil) {
			if result.StructuredContent != nil && isStructuredCopy(trimmed, result.StructuredContent) {
				continue
			}
			if (trimmed[0] == '{' || trimmed[0] == '[') && len(part) > resultfile.Threshold {
				decoder := json.NewDecoder(strings.NewReader(trimmed))
				decoder.UseNumber()
				var decoded any
				if decoder.Decode(&decoded) == nil && decoder.Decode(new(any)) == io.EOF {
					values = append(values, decoded)
					continue
				}
			}
		}
		values = append(values, part)
	}
	replaced, err := resultfile.ReplaceLargeStrings(dir, values)
	if err != nil {
		return "", err
	}
	texts := make([]string, 0, len(values))
	for i, part := range replaced.([]any) {
		if text, ok := part.(string); ok && (i != 0 || result.StructuredContent == nil) {
			texts = append(texts, text)
			continue
		}
		data, err := json.Marshal(part)
		if err != nil {
			return "", err
		}
		texts = append(texts, string(data))
	}
	return strings.Join(texts, "\n"), nil
}

// The MCP SDK decodes StructuredContent into the same JSON data types as
// json.Unmarshal. DeepEqual ignores differences in whitespace and object order.
func isStructuredCopy(text string, value any) bool {
	var decoded any
	return json.Unmarshal([]byte(text), &decoded) == nil && reflect.DeepEqual(decoded, value)
}
