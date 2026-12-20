package realtime

import (
	"strings"
	"testing"
	"time"
)

// 日時は指示ではなく会話の末尾に応答ごとに足し、指示を応答ごとに変えない。
func TestResponseAddsTimeNoticeInsteadOfChangingInstructions(t *testing.T) {
	s := newTestStage(t)
	s.cfg.Instructions = "固定の設定"
	before := time.Now()
	one, noticeText := startVoice(t, s, "first")
	_, timestamp, _ := strings.Cut(noticeText, "この時点の日時: ")
	timestamp, _, _ = strings.Cut(timestamp, "\n")
	now, err := time.Parse(time.RFC3339, timestamp)
	if err != nil || now.Before(before.Truncate(time.Second)) || now.After(time.Now()) {
		t.Fatalf("日時が違います: %s, %v", noticeText, err)
	}
	two, text := startVoice(t, s, "second")
	if one["instructions"] != two["instructions"] || !strings.Contains(text, "この時点の日時: ") {
		t.Fatal("日時のために会話AIへの指示が変わりました")
	}
}
