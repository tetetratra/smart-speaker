package attachments

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"

	"github.com/tetetratra/smart-speaker/internal/types"
	"golang.org/x/image/draw"
)

func resize(original types.PreparedConversationImage, src image.Image, format string, limit int) (types.PreparedConversationImage, error) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	edge := max(w, h)
	// 短辺が0になるほど細長い場合も、少なくとも1ピクセル残す。
	scale := func(n int) int { return max(1, int((int64(n)*int64(limit)+int64(edge)/2)/int64(edge))) }
	dst := image.NewRGBA(image.Rect(0, 0, scale(w), scale(h)))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	dst = orient(dst, exifOrientation(original.Data, format))

	var out bytes.Buffer
	if format == "jpeg" {
		err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 90})
		return types.PreparedConversationImage{Data: out.Bytes(), MediaType: "image/jpeg"}, err
	}
	// PNGとWebPの透明度を保つためPNGにする。
	err := png.Encode(&out, dst)
	return types.PreparedConversationImage{Data: out.Bytes(), MediaType: "image/png"}, err
}
