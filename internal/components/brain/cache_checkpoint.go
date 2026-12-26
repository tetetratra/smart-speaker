package brain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/tetetratra/smart-speaker/internal/types"
)

type historyCheckpoint struct {
	Count  int    `json:"record_count"`
	Digest string `json:"prefix_digest"`
}

// 履歴の末尾とは別に、確定済みの過去の末尾を持つ。除外後に履歴の末尾が一致しなくても過去は再利用できる。
type checkpointFile struct {
	historyCheckpoint
	Finalized historyCheckpoint `json:"finalized,omitzero"`
}

type checkpointCandidate struct {
	order uint64
	value checkpointFile
}

type checkpointStore struct {
	mu        sync.Mutex
	path      string
	snapshots uint64
	saved     checkpointCandidate
	persisted checkpointFile
}

func (s *checkpointStore) load(path string) {
	s.path = path
	if path == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return
	}
	if err == nil {
		var value checkpointFile
		err = json.Unmarshal(raw, &value)
		if err == nil && value.valid() && value.Finalized.valid() {
			s.saved.value = value
			s.persisted = value
			return
		}
		if err == nil {
			err = fmt.Errorf("境目の件数または照合値が不正です")
		}
	}
	log.Printf("brain: 履歴キャッシュの境目を読み込めないため、保存済みの境目は使いません: %v", err)
}

func (v historyCheckpoint) valid() bool {
	if v.Count == 0 {
		return v.Digest == ""
	}
	decoded, err := hex.DecodeString(v.Digest)
	return v.Count > 0 && err == nil && len(decoded) == sha256.Size
}

func (s *checkpointStore) snapshot() (uint64, checkpointFile) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshots++
	return s.snapshots, s.saved.value
}

// commit は最初のAPI応答が得られた後に呼ぶ。古い依頼が遅く終わっても新しい境目は戻さない。
func (s *checkpointStore) commit(candidate checkpointCandidate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if candidate.order <= s.saved.order {
		return
	}
	s.saved = candidate
	if s.path == "" || candidate.value == s.persisted {
		return
	}
	if err := writeCheckpoint(s.path, candidate.value); err != nil {
		log.Printf("brain: 履歴キャッシュの境目を保存できないため、この起動中だけ使います: %v", err)
		return
	}
	s.persisted = candidate.value
}

func writeCheckpoint(path string, value checkpointFile) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".brain-history-prefix-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	encodeErr := json.NewEncoder(f).Encode(value)
	closeErr := f.Close()
	if encodeErr != nil {
		return encodeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// makeCheckpoint は境目までにAPIへ渡す入力を照合する。IDが同じまま本文や画像が変わることもあるため、IDだけでは判定しない。
// 変わる依頼文と時刻、今回付ける履歴の境目は含めない。保存するのは件数と照合値だけ。
func makeCheckpoint(endpoint string, settings map[string]any, records []types.ConversationInput, content []any) (historyCheckpoint, error) {
	ids := make([]string, len(records))
	for i, record := range records {
		ids[i] = record.ID
	}
	// キャッシュ本体はAPIがモデルごとに区別する。モデル・推論強度の切替だけで
	// 会話履歴の区切りを変えないよう、入力内容とツール定義等だけで照合する。
	settings = maps.Clone(settings)
	delete(settings, "model")
	delete(settings, "reasoning")
	h := sha256.New()
	err := json.NewEncoder(h).Encode([]any{"brain-history-prefix-v1", endpoint, settings, ids, content})
	if err != nil {
		return historyCheckpoint{}, err
	}
	return historyCheckpoint{Count: len(ids), Digest: hex.EncodeToString(h.Sum(nil))}, nil
}
