package conversationhistory

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/webp"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// MaxImageBytes は1回の発言に添付できる画像の合計サイズ。
const MaxImageBytes = 20 << 20

var ErrInvalidImage = errors.New("画像は合計20MB以内のJPEG・PNG・WebPを指定してください")

func (s *Store) imagePath(id string) (string, error) {
	if _, err := uuid.Parse(id); err != nil {
		return "", ErrInvalidImage
	}
	return filepath.Join(filepath.Dir(s.path), "conversation-images", id), nil
}

// SaveImages はすべての画像を検証してから保存する。会話の記録には参照だけを入れる。
func (s *Store) SaveImages(urls []string) ([]types.ConversationImage, error) {
	images := make([]types.ConversationImage, 0, len(urls))
	var bodies [][]byte
	total := 0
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
		total += len(data)
		if total > MaxImageBytes {
			return nil, ErrInvalidImage
		}
		// 圧縮されたファイルが小さくても、展開時のメモリが極端に大きくなる画像は受け付けない。
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, ErrInvalidImage
		}
		if int64(config.Width)*int64(config.Height) > 50_000_000 {
			return nil, fmt.Errorf("%w（1枚5000万画素以内）", ErrInvalidImage)
		}
		if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
			return nil, ErrInvalidImage
		}
		images = append(images, types.ConversationImage{ID: uuid.NewString(), MediaType: mediaType, Size: len(data)})
		bodies = append(bodies, data)
	}
	for i, image := range images {
		path, _ := s.imagePath(image.ID)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			s.deleteImages(images[:i])
			return nil, err
		}
		if err := os.WriteFile(path, bodies[i], 0o600); err != nil {
			s.deleteImages(images[:i+1])
			return nil, err
		}
	}
	return images, nil
}

func (s *Store) deleteImages(images []types.ConversationImage) error {
	var errs []error
	for _, image := range images {
		path, err := s.imagePath(image.ID)
		if err == nil {
			err = os.Remove(path)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// DiscardImages は入力をキューへ届けられなかった場合に、まだ履歴に属していない画像を破棄する。
func (s *Store) DiscardImages(images []types.ConversationImage) error { return s.deleteImages(images) }

// SnapshotWithImages は履歴とその画像を一緒に読み出す。読み出し中はRemoveによる画像削除を待たせる。
func (s *Store) SnapshotWithImages() ([]types.ConversationRecord, map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	records := s.snapshotLocked()
	urls, err := s.imageURLsLocked(records)
	return records, urls, err
}

// ImageURLs はメモリ化する記録の画像を読み出す。画像を読めなければメモリ化を失敗させ、元の履歴を残す。
func (s *Store) ImageURLs(records []types.ConversationRecord) (map[string]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.imageURLsLocked(records)
}

func (s *Store) imageURLsLocked(records []types.ConversationRecord) (map[string]string, error) {
	urls := make(map[string]string)
	for _, record := range records {
		for _, image := range record.Images {
			path, err := s.imagePath(image.ID)
			if err != nil {
				return nil, err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("添付画像 %s の読み込み: %w", image.ID, err)
			}
			urls[image.ID] = "data:" + image.MediaType + ";base64," + base64.StdEncoding.EncodeToString(data)
		}
	}
	return urls, nil
}

// Image は履歴から参照されている画像だけを画面へ返す。
func (s *Store) Image(id string) ([]byte, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, record := range s.records {
		for _, image := range record.Images {
			if image.ID == id {
				path, err := s.imagePath(id)
				if err != nil {
					return nil, "", err
				}
				data, err := os.ReadFile(path)
				return data, image.MediaType, err
			}
		}
	}
	return nil, "", os.ErrNotExist
}
