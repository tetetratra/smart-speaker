package aiusage

import (
	"context"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tetetratra/smart-speaker/internal/components/conversationclock"
	"github.com/tetetratra/smart-speaker/internal/types"
)

func TestUsageRowEndsAfterThirtyMinutesOfQuiet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.jsonl")
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s, err := Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		clock := conversationclock.NewStage(conversationclock.Config{Actions: []conversationclock.QuietAction{s}, OnActive: s.Activate})
		go clock.Run(ctx)
		row := func() *Row {
			t.Helper()
			synctest.Wait()
			report := s.snapshot("")
			if len(report.Rows) != 1 {
				t.Fatalf("集計対象の会話が1件ではありません: %d", len(report.Rows))
			}
			return report.Rows[0]
		}
		clock.Upstream <- types.EventConversationActive{Source: types.RealtimeSource, RecordID: "first"}
		first := row()
		time.Sleep(10 * time.Minute)
		lastActivity := time.Now()
		clock.Upstream <- types.EventConversationActive{Source: types.RealtimeSource, RecordID: "next"}
		if got := row(); got.ID != first.ID {
			t.Fatal("会話が続いたのに別の行を開始しました")
		}
		time.Sleep(29*time.Minute + 59*time.Second)
		if got := row(); got.End != nil {
			t.Fatalf("最後の合図から29分59秒で終了しました: %v", got.End)
		}
		time.Sleep(time.Second)
		if got := row(); got.End == nil || !got.End.Equal(lastActivity.Add(30*time.Minute)) {
			t.Fatalf("最後の合図から30分ちょうどに閉じませんでした: %v", got.End)
		}
	})
}
