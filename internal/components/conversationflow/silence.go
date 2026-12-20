package conversationflow

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/types"
)

const silenceAfterPlayback = 5 * time.Second

// silenceState は、最新の頭脳AIの返答だけについて再生とユーザーの返事を待つ。
// 後続通知には別のIDを付け、ユーザーの入力後に届いた古い応答は読み上げない。
type silenceState struct {
	expected, peerID, requestID string
	reply                       types.ConversationRecord
	generation                  types.GenerationID
	selectionRevision           uint64
	deadline                    time.Time
	cancel                      context.CancelFunc
}

func (s *stage) cancelSilence() {
	if s.silence.cancel != nil {
		s.silence.cancel()
	}
	s.silence = silenceState{}
}

func (s *stage) expectBrainReply(id string) {
	s.cancelSilence()
	if s.cfg.Display != nil {
		s.silence.expected = id
	}
}

func (s *stage) trackPlayback(requestID string, record types.ConversationRecord) string {
	if requestID == "" || requestID != s.silence.expected || strings.TrimSpace(record.Text) == "" || record.Error != "" {
		return ""
	}
	s.silence.expected = ""
	s.silence.reply = record
	return record.ID
}

func (s *stage) playbackAcknowledged(e types.EventPlaybackAcknowledged) {
	p := &s.silence
	if e.ReplyID == "" || p.reply.ID != e.ReplyID || p.peerID != "" || !s.currentPlaybackSelection(e.PeerID, e.SelectionRevision) || !s.cfg.Generation.IsCurrent(e.GenerationID) {
		return
	}
	p.peerID, p.generation, p.selectionRevision = e.PeerID, e.GenerationID, e.SelectionRevision
	p.deadline = time.Now().Add(silenceAfterPlayback)
}

func (s *stage) silenceElapsed(ctx context.Context) {
	p := &s.silence
	if p.deadline.IsZero() {
		return
	}
	p.deadline = time.Time{}
	if s.turn != nil || s.judging != nil || !s.currentPlaybackSelection(p.peerID, p.selectionRevision) || !s.cfg.Generation.IsCurrent(p.generation) {
		s.cancelSilence()
		return
	}
	followupCtx, cancel := context.WithCancel(ctx)
	p.cancel, p.requestID = cancel, uuid.NewString()
	s.emit(ctx, types.EventBrainRequest{BrainRequest: types.BrainRequest{RequestID: p.requestID, GenerationID: p.generation,
		Silence: &types.SilenceFollowup{Reply: p.reply, Context: followupCtx}}})
}

func (s *stage) finishSilence(ctx context.Context, record types.ConversationRecord, noReply bool) {
	p := s.silence
	s.cancelSilence()
	if noReply || record.Recipient != "" || record.Error != "" || !s.currentPlaybackSelection(p.peerID, p.selectionRevision) || !s.cfg.Generation.IsCurrent(p.generation) {
		return
	}
	req := types.ResponseRequest{GenerationID: p.generation, Text: record.Text, Reference: record.Reference}
	// 普通の追い発話は一度だけ。続く区間を音読したときだけ、もう一度返事を待つ。
	if readAloud, _ := record.Metadata[types.BrainReadAloudMetadataKey].(bool); readAloud {
		s.silence.reply = record
		req.PlaybackReplyID = record.ID
	}
	s.emit(ctx, types.EventResponseRequest{ResponseRequest: req})
}

func (s *stage) currentPlaybackSelection(peerID string, revision uint64) bool {
	if s.cfg.Display == nil {
		return false
	}
	id, rev := s.cfg.Display.ActiveSelection()
	return id == peerID && rev == revision
}
