// Package attachments は本人投稿の画像を検証し、保存できる形にする。
package attachments

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"net/http"
	"strings"

	"github.com/tetetratra/smart-speaker/internal/types"
	_ "golang.org/x/image/webp"
)

// MaxImageBytes は1回の発言に添付できる画像の合計サイズ。
const MaxImageBytes = 20 << 20

var ErrInvalidImage = errors.New("画像は合計20MB以内のJPEG・PNG・WebPを指定してください")

// Prepare は全件を検証し、長辺が maxEdge を超える画像は縮小する。0 以下なら原寸のまま。
// 受信サイズとデコード前の画素数の制限を、縮小前の画像にも適用する。
func Prepare(urls []string, maxEdge int) ([]types.PreparedConversationImage, error) {
	images := make([]types.PreparedConversationImage, 0, len(urls))
	received, prepared := 0, 0
	for _, url := range urls {
		header, encoded, ok := strings.Cut(url, ",")
		data, err := base64.StdEncoding.DecodeString(encoded)
		if !ok || err != nil || len(data) == 0 {
			return nil, ErrInvalidImage
		}
		mediaType := http.DetectContentType(data)
		if (mediaType != "image/jpeg" && mediaType != "image/png" && mediaType != "image/webp") || header != "data:"+mediaType+";base64" {
			return nil, ErrInvalidImage
		}
		received += len(data)
		if received > MaxImageBytes {
			return nil, ErrInvalidImage
		}
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, ErrInvalidImage
		}
		if int64(config.Width)*int64(config.Height) > 50_000_000 {
			return nil, fmt.Errorf("%w（1枚5000万画素以内）", ErrInvalidImage)
		}
		src, format, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, ErrInvalidImage
		}
		img := types.PreparedConversationImage{Data: data, MediaType: mediaType}
		if maxEdge > 0 && max(config.Width, config.Height) > maxEdge {
			img, err = resize(img, src, format, maxEdge)
			if err != nil {
				return nil, fmt.Errorf("添付画像の縮小: %w", err)
			}
		}
		prepared += len(img.Data)
		if prepared > MaxImageBytes {
			return nil, fmt.Errorf("%w（縮小後も合計20MB以内）", ErrInvalidImage)
		}
		images = append(images, img)
	}
	return images, nil
}
