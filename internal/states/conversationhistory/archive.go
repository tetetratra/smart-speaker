package conversationhistory

import (
	"errors"
	"slices"

	"github.com/tetetratra/smart-speaker/internal/types"
)

// ArchivePrefix はメモリ化を終えた先頭の塊にアーカイブ済みと印を付ける。抽出中に追加された記録は対象にしない。
func (s *Store) ArchivePrefix(old []types.ConversationRecord) error {
	if len(old) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	next := slices.Clone(s.records)
	matched := 0
	for i := s.firstActive; i < len(next) && matched < len(old); i++ {
		if next[i].Archived {
			continue
		}
		if next[i].ID != old[matched].ID {
			break
		}
		next[i].Archived = true
		matched++
	}
	if matched != len(old) {
		return errors.New("メモリ化中に履歴の先頭が変わりました")
	}
	// 印を無視して原本を削除する旧版では、アーカイブ済みの履歴を開けないようにする。
	if err := s.saveLocked(next, archivedVersion); err != nil {
		return err
	}
	s.records, s.version = next, archivedVersion
	s.advanceFirstActive()
	if s.currentStart < s.firstActive {
		s.currentStart = s.firstActive
	}
	return nil
}

// WalkOriginals はアーカイブ済みのものも含めた原本を、追加順の新しい方から visit が false を返すまでたどる。
// 既存要素は変更せず、追加か差し替えだけを行うため、訪問中はストアをロックしない。
func (s *Store) WalkOriginals(visit func(types.ConversationRecord) bool) error {
	s.mu.RLock()
	records := s.records
	s.mu.RUnlock()
	for _, record := range slices.Backward(records) {
		if !visit(cloneRecord(record.ConversationRecord)) {
			break
		}
	}
	return nil
}
