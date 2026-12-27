package tools

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image/jpeg"
	"strings"
)

// ImageResult はツールが返す画像。Executorが文章の結果から分け、頭脳AIが添付画像として保存・送信する。
// MCPなどの任意のJSON結果を画像と誤認しないよう、Goの型で区別する。
type ImageResult struct{ URL string }

const ImageResultKey = "image"

func (i ImageResult) Validate() error {
	prefix := "data:image/jpeg;base64,"
	if !strings.HasPrefix(i.URL, prefix) {
		return fmt.Errorf("ツール画像はJPEGのdata URLにしてください")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(i.URL, prefix))
	if err != nil || len(data) == 0 || len(data) > 3<<20 {
		return fmt.Errorf("ツール画像が壊れているか3MiBを超えています")
	}
	if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("ツール画像をJPEGとして読めません: %w", err)
	}
	return nil
}
