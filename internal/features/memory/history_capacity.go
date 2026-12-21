package memory

import (
	"sync/atomic"
	"time"
)

// HistoryCapacity は、メモリ化の設定と直近の測定結果を会話履歴画面に公開する。
// 測定結果はプロセス内だけに保持し、再起動後は次の判定まで未計測とする。
type HistoryCapacity struct {
	maxBytes    int
	retainBytes int
	enabled     bool
	last        atomic.Pointer[historyMeasurement]
}

type historyMeasurement struct {
	Bytes     int       `json:"bytes"`
	CheckedAt time.Time `json:"checked_at"`
}

type HistoryCapacitySnapshot struct {
	MaxBytes    int                 `json:"max_bytes"`
	RetainBytes int                 `json:"retain_bytes"`
	Enabled     bool                `json:"enabled"`
	Last        *historyMeasurement `json:"last_measurement"`
}

func NewHistoryCapacity(maxBytes, retainBytes int, enabled bool) *HistoryCapacity {
	if maxBytes <= 0 {
		maxBytes, retainBytes = DefaultMaxHistoryBytes, DefaultRetainHistoryBytes
	} else if retainBytes <= 0 {
		retainBytes = maxBytes
	}
	return &HistoryCapacity{maxBytes: maxBytes, retainBytes: retainBytes, enabled: enabled}
}

func (c *HistoryCapacity) Snapshot() HistoryCapacitySnapshot {
	return HistoryCapacitySnapshot{MaxBytes: c.maxBytes, RetainBytes: c.retainBytes, Enabled: c.enabled, Last: c.last.Load()}
}

func (c *HistoryCapacity) record(bytes int, checkedAt time.Time) {
	c.last.Store(&historyMeasurement{Bytes: bytes, CheckedAt: checkedAt})
}
