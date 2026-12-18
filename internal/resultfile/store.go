// Package resultfile stores large tool outputs in a shared workspace.
package resultfile

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Threshold is the maximum UTF-8 byte length of an inline string result.
const Threshold = 10_000

type Reference struct {
	FilePath  string `json:"file_path"`
	SizeBytes int64  `json:"size_bytes"`
}

// StoreText leaves short text inline and stores longer text without decoding it.
func StoreText(dir, text string) (any, error) {
	if len(text) <= Threshold {
		return text, nil
	}
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("tool result directory must be absolute")
	}
	f, err := os.CreateTemp(dir, "result-")
	if err != nil {
		return nil, fmt.Errorf("create tool result file: %w", err)
	}
	remove := true
	defer func() {
		if remove {
			_ = os.Remove(f.Name())
		}
	}()
	_, writeErr := io.WriteString(f, text)
	// The runner's non-root user reads this dedicated input directory through a
	// read-only mount. The mount's permissions prevent the runner from modifying it.
	if writeErr == nil {
		writeErr = f.Chmod(0644)
	}
	closeErr := f.Close()
	if writeErr != nil {
		return nil, fmt.Errorf("write tool result file: %w", writeErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close tool result file: %w", closeErr)
	}
	remove = false
	return Reference{FilePath: f.Name(), SizeBytes: int64(len(text))}, nil
}

// ReplaceLargeStrings visits strings in decoded JSON and replaces only those
// that exceed Threshold. Callers keep ownership of the original decoded value.
func ReplaceLargeStrings(dir string, value any) (any, error) {
	var written []string
	result, err := replaceLargeStrings(dir, value, &written)
	if err != nil {
		for _, path := range written {
			_ = os.Remove(path)
		}
	}
	return result, err
}

func replaceLargeStrings(dir string, value any, written *[]string) (any, error) {
	switch v := value.(type) {
	case string:
		out, err := StoreText(dir, v)
		if ref, ok := out.(Reference); ok {
			*written = append(*written, ref.FilePath)
		}
		return out, err
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			replaced, err := replaceLargeStrings(dir, item, written)
			if err != nil {
				return nil, err
			}
			out[key] = replaced
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			replaced, err := replaceLargeStrings(dir, item, written)
			if err != nil {
				return nil, err
			}
			out[i] = replaced
		}
		return out, nil
	default:
		return value, nil
	}
}
