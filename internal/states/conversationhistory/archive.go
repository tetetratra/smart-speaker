package conversationhistory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// ArchivePrefix はメモリ化を終えた先頭の塊を退避する。抽出中に追加された記録は残す。
func (s *Store) ArchivePrefix(old []types.ConversationRecord) error {
	if len(old) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, record := range old {
		if i >= len(s.records) || s.records[i].ID != record.ID {
			return fmt.Errorf("メモリ化中に履歴の先頭が変わりました")
		}
	}

	// 退避ファイルを先に確定する。次の履歴の置き換えに失敗した場合や途中で停止した場合、
	// 未参照のファイルは読み出されず、同じ塊を再試行しても同じ名前になる。
	raw, err := json.Marshal(filePayload{Version: currentVersion, Records: s.records[:len(old)], Archive: s.archive})
	if err != nil {
		return err
	}
	id := fmt.Sprintf("%x", sha256.Sum256(raw))
	if err := writeArchive(s.archivePath(id), raw); err != nil {
		return err
	}
	retained := slices.Clone(s.records[len(old):])
	if err := s.saveLocked(retained, id); err != nil {
		return err
	}
	s.records, s.archive = retained, id
	return nil
}

func (s *Store) archivePath(id string) string {
	return filepath.Join(s.path+".archive", id+".json")
}

func writeArchive(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(raw)
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// WalkOriginals は退避分を含む原本を記録順の新しい方から、visit が false を返すまでたどる。
// 現在の履歴と参照を同時に取得し、過去の塊の読み出し中は会話の書き込みを止めない。
func (s *Store) WalkOriginals(visit func(types.ConversationRecord) bool) error {
	s.mu.RLock()
	records, id := s.snapshotLocked(), s.archive
	s.mu.RUnlock()
	for {
		for _, record := range slices.Backward(records) {
			if !visit(record) {
				return nil
			}
		}
		if id == "" {
			return nil
		}
		if hash, err := hex.DecodeString(id); err != nil || len(hash) != sha256.Size {
			return fmt.Errorf("会話履歴の退避先が不正です")
		}
		raw, err := os.ReadFile(s.archivePath(id))
		if err != nil {
			return err
		}
		if fmt.Sprintf("%x", sha256.Sum256(raw)) != id {
			return fmt.Errorf("退避した会話履歴の内容が一致しません: %s", id)
		}
		payload, err := decodePayload(raw)
		if err != nil {
			return err
		}
		records, id = payload.Records, payload.Archive
	}
}
