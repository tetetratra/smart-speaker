package conversationhistory

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func (s *Store) imagePath(id string) (string, error) {
	if _, err := uuid.Parse(id); err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(s.path), "conversation-images", id), nil
}

// SaveImages は検証・前処理済みの画像を保存する。会話の記録には参照だけを入れる。
func (s *Store) SaveImages(prepared []types.PreparedConversationImage) ([]types.ConversationMediaRecord, error) {
	images := make([]types.ConversationMediaRecord, 0, len(prepared))
	for i, item := range prepared {
		image := types.ConversationMediaRecord{MediaID: uuid.NewString(), MediaType: item.MediaType, SizeBytes: len(item.Data)}
		images = append(images, image)
		path, _ := s.imagePath(image.MediaID)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			s.deleteImages(images[:i])
			return nil, err
		}
		if err := os.WriteFile(path, item.Data, 0o600); err != nil {
			s.deleteImages(images[:i+1])
			return nil, err
		}
	}
	return images, nil
}

func (s *Store) deleteImages(images []types.ConversationMediaRecord) error {
	var errs []error
	for _, image := range images {
		path, err := s.imagePath(image.MediaID)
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
func (s *Store) DiscardImages(images []types.ConversationMediaRecord) error {
	return s.deleteImages(images)
}

// SnapshotWithImages は退避前の履歴とその画像をすべて読み出す。
func (s *Store) SnapshotWithImages() ([]types.ConversationInput, map[string]string, error) {
	records := s.Snapshot()
	urls, err := s.ImageURLs(records)
	return records, urls, err
}

// ImageURLs は指定の記録の添付画像を読み出す。原本の退避後も画像IDは変わらない。
func (s *Store) ImageURLs(records []types.ConversationInput) (map[string]string, error) {
	urls := make(map[string]string)
	for _, record := range records {
		image, ok := record.Record.(types.ConversationMediaRecord)
		if !ok || !strings.HasPrefix(image.MediaType, "image/") {
			continue
		}
		if _, ok := urls[image.MediaID]; ok {
			continue
		}
		path, err := s.imagePath(image.MediaID)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("添付画像 %s の読み込み: %w", image.MediaID, err)
		}
		urls[image.MediaID] = "data:" + image.MediaType + ";base64," + base64.StdEncoding.EncodeToString(data)
	}
	return urls, nil
}

// Image は現在の履歴から参照されている画像だけを画面へ返す。
func (s *Store) Image(id string) ([]byte, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	image, err := s.recordedImageLocked(id, false)
	if err != nil {
		return nil, "", err
	}
	path, err := s.imagePath(image.MediaID)
	if err != nil {
		return nil, "", err
	}
	data, err := os.ReadFile(path)
	return data, image.MediaType, err
}

// RecordedImageRef は退避済みを含め、履歴に属して実体が残る画像の参照を返す。
func (s *Store) RecordedImageRef(id string) (types.ConversationMediaRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	image, err := s.recordedImageLocked(id, true)
	if err != nil {
		return types.ConversationMediaRecord{}, err
	}
	path, err := s.imagePath(image.MediaID)
	if err != nil {
		return types.ConversationMediaRecord{}, err
	}
	file, err := os.Stat(path)
	if err != nil {
		return types.ConversationMediaRecord{}, err
	}
	if !file.Mode().IsRegular() {
		return types.ConversationMediaRecord{}, os.ErrNotExist
	}
	return image, nil
}

func (s *Store) recordedImageLocked(id string, includeArchived bool) (types.ConversationMediaRecord, error) {
	start := s.firstActive
	if includeArchived {
		start = 0
	}
	for _, record := range s.records[start:] {
		if record.Archived && !includeArchived {
			continue
		}
		image, ok := record.Input.Record.(types.ConversationMediaRecord)
		if ok && image.MediaID == id && strings.HasPrefix(image.MediaType, "image/") {
			return image, nil
		}
	}
	return types.ConversationMediaRecord{}, os.ErrNotExist
}
