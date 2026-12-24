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
	reply                       types.ConversationInput
	generation                  types.GenerationID
	selectionRevision           uint64
	followups                   int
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

func (s *stage) trackPlayback(decision types.EventBrainDecision) string {
	requestID, record := decision.RequestID, decision.Record
	if decision.Interim || requestID == "" || requestID != s.silence.expected {
		return ""
	}
	s.silence.expected = ""
	if !decision.FollowUpOnSilence || strings.TrimSpace(record.TextRecord().Text) == "" || record.Error != "" {
		return ""
	}
	s.silence.reply = record
	s.cfg.Usage.Silence("opt_in", record.ID)
	return record.ID
}

func (s *stage) playbackAcknowledged(e types.EventPlaybackAcknowledged) {
	p := &s.silence
	if e.ReplyID == "" || p.reply.ID != e.ReplyID || p.peerID != "" || !s.currentPlaybackSelection(e.PeerID, e.SelectionRevision) || !s.cfg.Generation.IsCurrent(e.GenerationID) {
		return
	}
	p.peerID, p.generation, p.selectionRevision = e.PeerID, e.GenerationID, e.SelectionRevision
	p.deadline = time.Now().Add(silenceAfterPlayback)
	s.cfg.Usage.Silence("playback", e.ReplyID)
}

func (s *stage) silenceElapsed(ctx context.Context) {
	p := &s.silence
	if p.deadline.IsZero() {
		return
	}
	p.deadline = time.Time{}
	if s.turn != nil || !s.currentPlaybackSelection(p.peerID, p.selectionRevision) || !s.cfg.Generation.IsCurrent(p.generation) {
		s.cancelSilence()
		return
	}
	followupCtx, cancel := context.WithCancel(ctx)
	p.cancel, p.requestID = cancel, uuid.NewString()
	s.cfg.Usage.Silence("notice", p.reply.ID)
	s.emit(ctx, types.EventBrainRequest{BrainRequest: types.BrainRequest{RequestID: p.requestID, GenerationID: p.generation,
		Silence: &types.SilenceFollowup{Number: p.followups + 1, Reply: p.reply, Context: followupCtx}}})
}

func (s *stage) finishSilence(ctx context.Context, decision types.EventBrainDecision) {
	record := decision.Record
	p := s.silence
	s.cancelSilence()
	if decision.NoReply || record.Recipient != "" || record.Error != "" || strings.TrimSpace(record.TextRecord().Text) == "" || !s.currentPlaybackSelection(p.peerID, p.selectionRevision) || !s.cfg.Generation.IsCurrent(p.generation) {
		return
	}
	req := types.ResponseRequest{ResponseAuthor: types.ResponseAuthorBrain, UsageReplyID: record.ID, UsageFollowup: true, GenerationID: p.generation, Text: record.TextRecord().Text, Reference: decision.Reference}
	if decision.FollowUpOnSilence {
		s.silence.reply = record
		s.silence.followups = p.followups + 1
		req.PlaybackReplyID = record.ID
		s.cfg.Usage.Silence("opt_in", record.ID)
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
