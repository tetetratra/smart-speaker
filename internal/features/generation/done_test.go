package generation

import "testing"

func TestDoneClosesAtNextGeneration(t *testing.T) {
	s := NewStore()
	a := s.Next()
	done := s.Done(a)
	select {
	case <-done:
		t.Fatal("現在の世代が終了した")
	default:
	}
	b := s.Next()
	select {
	case <-done:
	default:
		t.Fatal("古い世代の通知がない")
	}
	select {
	case <-s.Done(a):
	default:
		t.Fatal("既に古い世代の通知がない")
	}
	select {
	case <-s.Done(b):
		t.Fatal("新しい世代が終了した")
	default:
	}
}
