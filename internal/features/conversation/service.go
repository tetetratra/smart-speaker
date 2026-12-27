// Package conversation は、画面や外部の会話相手からの入力と、共有履歴の取得を扱う。
package conversation

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/conversation/attachments"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/features/participants"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
)

var ErrInvalidInput = errors.New("senderとtextに空でない文字列を指定してください")
var ErrEmptyText = errors.New("textに空でない文字列を指定してください")

type Service struct {
	Participants    *participants.Store
	History         *conversationhistory.Store
	HistoryCapacity *memory.HistoryCapacity
	Deliver         func(context.Context, types.ConversationInput) error
	// PrepareImages は添付の検証と前処理。nil なら検証だけ行う。
	PrepareImages func([]string) ([]types.PreparedConversationImage, error)
}

// Submit は名前の登録を終えてから入力を渡す。頭脳AIの完了は待たない。
func (s *Service) Submit(ctx context.Context, sender, text string) (time.Time, error) {
	sender, text = strings.TrimSpace(sender), strings.TrimSpace(text)
	if sender == "" || text == "" {
		return time.Time{}, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return time.Time{}, err
	}
	if err := s.Participants.Register(sender); err != nil {
		return time.Time{}, err
	}
	accepted := time.Now().UTC()
	err := s.Deliver(ctx,
		types.ConversationInput{ID: "input/" + uuid.NewString(), Role: types.RoleUserPost, Source: "http", Sender: sender, Title: sender + "から", CreatedAt: accepted, External: true, Record: types.ConversationRecord{Text: text}, ConversationFlags: types.ConversationFlags{ModelShouldRespond: true, UserAlreadyKnows: true}},
	)
	return accepted, err
}

// SubmitUser は本人の文字入力を渡す。応答を求めたときだけ、頭脳AIに音声での返答を依頼する。
func (s *Service) SubmitUser(ctx context.Context, text string, modelShouldRespond bool, imageURLs ...string) (time.Time, error) {
	text = strings.TrimSpace(text)
	if text == "" && (modelShouldRespond || len(imageURLs) == 0) {
		return time.Time{}, ErrEmptyText
	}
	if err := ctx.Err(); err != nil {
		return time.Time{}, err
	}
	var images []types.ConversationMediaRecord
	if len(imageURLs) > 0 {
		prepare := s.PrepareImages
		if prepare == nil {
			prepare = func(urls []string) ([]types.PreparedConversationImage, error) { return attachments.Prepare(urls, 0) }
		}
		prepared, err := prepare(imageURLs)
		if err != nil {
			return time.Time{}, err
		}
		images, err = s.History.SaveImages(prepared)
		if err != nil {
			return time.Time{}, err
		}
	}
	accepted := time.Now().UTC()
	for i, image := range images {
		input := types.ConversationInput{
			ID: "input/" + uuid.NewString(), Role: types.RoleUserPost, Source: types.TextInputSource,
			Title: "画像", CreatedAt: accepted, Record: image,
			ConversationFlags: types.ConversationFlags{UserAlreadyKnows: true, RetainTitleOnly: true},
		}
		if err := s.Deliver(ctx, input); err != nil {
			return accepted, errors.Join(err, s.History.DiscardImages(images[i:]))
		}
	}
	if text == "" {
		return accepted, nil
	}
	err := s.Deliver(ctx, types.ConversationInput{
		ID: "input/" + uuid.NewString(), Role: types.RoleUserPost, Source: types.TextInputSource,
		Title: "ユーザー: " + text, CreatedAt: accepted, Record: types.ConversationRecord{Text: text},
		ConversationFlags: types.ConversationFlags{ModelShouldRespond: modelShouldRespond, RealtimeContext: !modelShouldRespond},
	})
	return accepted, err
}

func (s *Service) Since(since time.Time) []types.ConversationInput {
	result, _ := s.SinceWithBoundary(since)
	return result
}

func (s *Service) SinceWithBoundary(since time.Time) ([]types.ConversationInput, string) {
	result := []types.ConversationInput{}
	records, _, startID := s.History.ConversationSnapshot()
	for _, record := range records {
		if !record.CreatedAt.Before(since) {
			result = append(result, record)
		}
	}
	return result, startID
}
