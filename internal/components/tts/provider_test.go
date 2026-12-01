package tts

import "testing"

func TestTTSDurationSeconds(t *testing.T) {
	bytes := int64(ttsPCMOutputSampleRate * ttsPCMOutputBytesPerSample * ttsPCMOutputChannels)
	if got := ttsDurationSeconds(bytes); got != 1.5 {
		t.Fatalf("ttsDurationSeconds() = %v, want 1.5", got)
	}
}

func TestTTSDurationSecondsReturnsZeroForEmptyAudio(t *testing.T) {
	if got := ttsDurationSeconds(0); got != 0 {
		t.Fatalf("ttsDurationSeconds() = %v, want 0", got)
	}
}
