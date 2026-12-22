package realtime

import (
	"strings"
	"testing"
	"time"
)

func TestQuietNoteReflectsElapsedTime(t *testing.T) {
	s := newTestStage(t)
	s.lastTalk = time.Now().Add(-10 * time.Minute)
	startVoice(t, s, "first")
	if !strings.Contains(s.voiceNotes(s.voice), "10分") {
		t.Fatal(s.voiceNotes(s.voice))
	}
}
