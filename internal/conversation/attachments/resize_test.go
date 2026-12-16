package attachments

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestResizeURLKeepsSmallPNGByteForByte(t *testing.T) {
	pic := image.NewNRGBA(image.Rect(0, 0, 960, 45))
	pic.SetNRGBA(2, 2, color.NRGBA{G: 180, A: 130})
	var b bytes.Buffer
	if err := png.Encode(&b, pic); err != nil {
		t.Fatal(err)
	}
	original := "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	got, err := Prepare([]string{original}, 960)
	if err != nil || len(got) != 1 || !bytes.Equal(got[0].Data, b.Bytes()) || got[0].MediaType != "image/png" {
		t.Fatal("上限以下の小さい画像が変更されました", err)
	}
}

func TestResizeHonorsEXIFInAcceptedFormats(t *testing.T) {
	for _, format := range []string{"jpeg", "png", "webp"} {
		t.Run(format, func(t *testing.T) {
			raw := fixtureWithOrientation(t, format, 6)
			original := "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(raw)
			got, err := Prepare([]string{original}, 960)
			if err != nil {
				t.Fatal(err)
			}
			wantMIME := "image/png"
			if format == "jpeg" {
				wantMIME = "image/jpeg"
			}
			if len(got) != 1 || got[0].MediaType != wantMIME {
				t.Fatal("縮小後の画像形式が違います")
			}
			pic, _, err := image.Decode(bytes.NewReader(got[0].Data))
			if err != nil {
				t.Fatal(err)
			}
			if pic.Bounds().Size() != image.Pt(480, 960) {
				t.Fatalf("時計回りに90度回転・縮小した寸法ではありません: %v", pic.Bounds())
			}
			r1, _, b1, _ := pic.At(240, 120).RGBA()
			r2, _, b2, _ := pic.At(240, 840).RGBA()
			if r1 < 0xc000 || b1 > 0x1000 || r2 > 0x1000 || b2 < 0xc000 {
				t.Fatalf("左の赤が上、右の青が下に移動していません: %x %x %x %x", r1, b1, r2, b2)
			}
		})
	}
}

func TestOrientAllEXIFValues(t *testing.T) {
	pic := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for y := range 2 {
		for x := range 3 {
			pic.SetRGBA(x, y, color.RGBA{R: byte(1 + x + 3*y), A: 255})
		}
	}
	for i, want := range [][]byte{
		{1, 2, 3, 4, 5, 6}, {3, 2, 1, 6, 5, 4},
		{6, 5, 4, 3, 2, 1}, {4, 5, 6, 1, 2, 3},
		{1, 4, 2, 5, 3, 6}, {4, 1, 5, 2, 6, 3},
		{6, 3, 5, 2, 4, 1}, {3, 6, 2, 5, 1, 4},
	} {
		got := orient(pic, uint16(i+1))
		var red []byte
		for y := range got.Bounds().Dy() {
			for x := range got.Bounds().Dx() {
				red = append(red, got.RGBAAt(x, y).R)
			}
		}
		if !bytes.Equal(red, want) {
			t.Errorf("orientation %d: got %v, want %v", i+1, red, want)
		}
	}
}

func TestResizeCorruptEXIFFallsBackToPixels(t *testing.T) {
	raw := fixtureWithOrientation(t, "jpeg", 18)
	// TIFFのヘッダーだけを壊しても、画像自体は読める。
	off := bytes.Index(raw, []byte{'I', 'I', 42, 0})
	if off < 0 {
		t.Fatal("試験画像にEXIFがありません")
	}
	raw[off] = 'x'
	prepared, err := Prepare([]string{imageDataURL("image/jpeg", raw)}, 960)
	if err != nil {
		t.Fatal(err)
	}
	pic, _, err := image.Decode(bytes.NewReader(prepared[0].Data))
	if err != nil || pic.Bounds().Size() != image.Pt(960, 480) {
		t.Fatal("EXIFが壊れた画像を縮小できません", err)
	}
}

func imageDataURL(media string, data []byte) string {
	return "data:" + media + ";base64," + base64.StdEncoding.EncodeToString(data)
}

func TestPrepareRejectsInvalidInputBeforeSaving(t *testing.T) {
	valid := imageDataURL("image/png", fixtureWithOrientation(t, "png", 1))
	for _, bad := range []string{
		"data:image/png;base64,invalid",
		"https://example.com/image.png",
		imageDataURL("image/png", []byte{137, 80, 78, 71, 13, 10, 26, 10}),
		imageDataURL("image/png", []byte("not an image")),
		imageDataURL("image/jpeg", fixtureWithOrientation(t, "png", 1)),
	} {
		got, err := Prepare([]string{valid, bad}, 960)
		if !errors.Is(err, ErrInvalidImage) || got != nil {
			t.Fatal("1件でも不正な添付があれば一括で拒否する想定です", err)
		}
	}
}

func fixtureWithOrientation(t *testing.T, format string, direction byte) []byte {
	t.Helper()
	exif := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, // little-endian TIFF、IFD0まで8バイト
		1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, direction, 0, 0, 0, 0, 0, 0, 0}
	if format == "webp" {
		// ImageMagickのlossless WebPで生成した、左半分が赤・右半分が青の架空の画像。
		const fixture = "UklGRkoAAABXRUJQVlA4TD4AAAAvr8SVAA8Q87//8x8OyKRt5t/0DPRPRP8n4KUr5T/+4z/+4z/+4z/+4z/+4z/+4z/+4z/+4z/+4z/+4z8OAw=="
		raw, err := base64.StdEncoding.DecodeString(fixture)
		if err != nil {
			t.Fatal(err)
		}
		// VP8XのEXIFフラグと1200x600の範囲を付ける。
		chunk := append([]byte("VP8X"), 10, 0, 0, 0, 8, 0, 0, 0, 0xaf, 4, 0, 0x57, 2, 0)
		out := append(append(append(bytes.Clone(raw[:12]), chunk...), raw[12:]...), []byte("EXIF")...)
		out = append(binary.LittleEndian.AppendUint32(out, uint32(len(exif))), exif...)
		binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
		return out
	}
	source := image.NewRGBA(image.Rect(0, 0, 1200, 600))
	for y := range 600 {
		for x := range 1200 {
			c := color.RGBA{R: 255, A: 255}
			if x >= 600 {
				c = color.RGBA{B: 255, A: 255}
			}
			source.SetRGBA(x, y, c)
		}
	}
	var encoded bytes.Buffer
	if format == "jpeg" {
		if err := jpeg.Encode(&encoded, source, nil); err != nil {
			t.Fatal(err)
		}
		segment := []byte{0xff, 0xe1, 0, byte(len(exif) + 8), 'E', 'x', 'i', 'f', 0, 0}
		raw := encoded.Bytes()
		return append(append(append(bytes.Clone(raw[:2]), segment...), exif...), raw[2:]...)
	}
	if err := png.Encode(&encoded, source); err != nil {
		t.Fatal(err)
	}
	raw := encoded.Bytes()
	chunk := append([]byte("eXIf"), exif...)
	out := binary.BigEndian.AppendUint32(bytes.Clone(raw[:33]), uint32(len(exif)))
	out = append(out, chunk...)
	out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
	return append(out, raw[33:]...)
}
