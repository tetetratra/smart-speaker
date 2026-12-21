package realtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/openaiapi"
	"github.com/tetetratra/smart-speaker/internal/types"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type serverEvent struct {
	Type           string `json:"type"`
	ItemID         string `json:"item_id"`
	PreviousItemID string `json:"previous_item_id"`
	Item           struct{ ID string }
	Response       struct {
		ID, Status    string
		StatusDetails struct {
			Error *openaiapi.Error `json:"error"`
		} `json:"status_details"`
		Metadata map[string]string
		Output   []struct {
			Type, Name, Arguments, Status string
			Content                       []struct{ Type string }
		}
		Usage *usage
		Model string
	} `json:"response"`
	Error openaiapi.Error `json:"error"`
}

func (s *stage) serverEvent(ctx context.Context, data []byte) {
	var e serverEvent
	if json.Unmarshal(data, &e) != nil {
		return
	}
	if e.Type == "response.done" && s.cfg.Usage != nil {
		s.observeResponse(e)
	}
	if s.refreshWakeMode(ctx) {
		return
	}
	s.refreshWakeConversation()
	// 選択変更と次の音声フレームの間にも、旧端末のRealtime通知が届く。
	if s.vad != nil && s.cfg.Display != nil {
		s.selectInput(ctx)
	}
	if e.Type == "input_audio_buffer.cleared" {
		if s.clearing > 0 {
			s.clearing--
		}
		return
	}
	// まどろみへ戻る前や、受け持つ端末が替わる前に、クラウド側へ残った音声イベントも受け付けない。
	if s.wakeGated || s.clearing > 0 {
		switch e.Type {
		case "input_audio_buffer.committed":
			if e.ItemID != "" {
				s.transport.send(map[string]any{"type": "conversation.item.delete", "item_id": e.ItemID})
			}
			return
		case "input_audio_buffer.speech_started", "input_audio_buffer.speech_stopped":
			return
		}
	}
	switch e.Type {
	case "session.updated":
		if s.ready {
			return
		}
		s.ready = true
		s.setupDeadline = time.Time{}
		s.started = time.Now()
		s.connecting = false
		// 接続が変わり、この時点から会話AIが新しい文脈を使うことを履歴に残す。画面には出さない。
		s.saveRecord(ctx, types.ConversationInput{Record: types.ConversationRecord{ID: fmt.Sprintf("%d/session", s.epoch), Role: types.RoleSystem, Title: "音声セッション開始", Text: "[音声AIの会話セッションを開始]", Source: types.SessionStartSource, CreatedAt: s.started}, ConversationFlags: types.ConversationFlags{UserAlreadyKnows: true, RetainTitleOnly: true}})
		for _, pcm := range s.pendingAudio {
			if s.wakeGated {
				break
			}
			s.transport.send(map[string]any{"type": "input_audio_buffer.append", "audio": encodeAudio(pcm)})
		}
		s.pendingAudio = nil
		s.status(ctx, "connected", "")
		s.publishVADWaiting(ctx)
		s.flushExternal()
		s.maybeRespond(ctx)
	case "input_audio_buffer.speech_started":
		if e.ItemID == "" || e.ItemID == s.awaitingInputCommit || (s.voice != nil && e.ItemID == s.voice.itemID) {
			return
		}
		s.cancelVoice()
		voiceCtx, cancel := context.WithCancel(ctx)
		p := &voiceTurn{itemID: e.ItemID, generation: s.cfg.Generation.Current(), ctx: voiceCtx, cancel: cancel, paused: s.hasPendingOutput()}
		if s.cfg.Display != nil {
			p.peerID, p.selectionRevision = s.cfg.Display.ActiveSelection()
		}
		s.voice = p
		s.awaitingInputCommit = e.ItemID
		s.speaking = true
		// 相槌なら以前の発話を続けるので、世代は進めず、読み上げだけ止める。
		s.cfg.Pause.SpeechStarted()
		s.emit(ctx, types.EventSpeechStart{})
	case "input_audio_buffer.speech_stopped":
		if s.voice == nil || e.ItemID != s.voice.itemID || !s.speaking {
			return
		}
		s.speaking = false
		s.cfg.Pause.SpeechStopped(playbackpause.AutoResumeAfter)
		s.emit(ctx, types.EventSpeechEnd{})
		s.maybeRespond(ctx)
	case "input_audio_buffer.committed":
		if e.ItemID != "" && e.ItemID == s.awaitingInputCommit {
			s.awaitingInputCommit = ""
			s.requestVoiceReply()
		}
		s.maybeRespond(ctx)
	case "conversation.item.added", "conversation.item.created":
		s.previous[e.Item.ID] = e.PreviousItemID
		delete(s.repairs, e.Item.ID)
		s.maybeRespond(ctx)
	case "conversation.item.deleted":
		delete(s.repairs, e.ItemID)
		s.maybeRespond(ctx)
	case "response.created":
		s.voiceResponseCreated(e)
	case "response.done":
		// 接続や設定だけ成功しても、残高不足などで生成できない場合は試行回数を戻さない。
		if s.ready && e.Response.Status == "completed" {
			s.reconnect = reconnectState{}
			s.stopRetryTimer()
		}
		logUsage(e.Response.Usage)
		s.voiceResponseDone(ctx, e)
		s.maybeRespond(ctx)
	case "error":
		s.apiError(ctx, &e.Error)
	}
}

// speak は、渡された文章（先に作っておいた候補）を assistant の item として会話に足し、その item の ID で読み上げへ流す。
// 読み上げ済みの記録や、遮られたときの修復は、ふつうの応答と同じくこの ID で扱える。
func (s *stage) speak(ctx context.Context, gen types.GenerationID, req types.ResponseRequest) {
	text := req.Text
	id := s.addAssistantText(text)
	s.items[id] = &assistantItem{responseAuthor: req.ResponseAuthor, generation: gen, generated: text, playbackReplyID: req.PlaybackReplyID, usageOrigin: req.UsageReplyID, usageFollowup: req.UsageFollowup}
	s.itemOrder = append(s.itemOrder, id)
	s.pendingOutput[id] = true
	s.emit(ctx, types.EventResponseText{ResponseText: types.ResponseText{GenerationID: gen, ResponseID: id, ItemID: id, Text: text}})
	s.emit(ctx, types.EventResponseText{ResponseText: types.ResponseText{GenerationID: gen, ResponseID: id, ItemID: id, Done: true}})
}

// addAssistantText は、今のセッションにアシスタントの文章を足す。
func (s *stage) addAssistantText(text string) string {
	id := "item_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:24]
	s.transport.send(map[string]any{"type": "conversation.item.create", "item": map[string]any{"id": id, "type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": text}}}})
	return id
}

const interruptedText = "[ユーザーが話す前のアシスタントの発話は、途中で遮られていました]"

func (s *stage) recordInterruption(ctx context.Context, generation types.GenerationID) {
	for _, id := range s.itemOrder {
		item := s.items[id]
		if item == nil || item.generation != generation || !s.pendingOutput[id] || sameSpokenText(item.generated, item.sent) {
			continue
		}
		s.saveRecord(ctx, types.ConversationInput{Record: types.ConversationRecord{ID: fmt.Sprintf("%d/%s/interrupted", s.epoch, id), Role: types.RoleSystem, Title: "音声応答を中断", Text: interruptedText, GenerationID: generation, Source: types.RealtimeSource, CreatedAt: time.Now()}, ConversationFlags: types.ConversationFlags{UserAlreadyKnows: true, RetainTitleOnly: true}})
		return
	}
}

// sent は読み上げの区切りを送り終えるたびに、その文章を1件の記録として足す。
// 遮られた応答は、送り終えた区切りまでが履歴に残る。区切りの ID は応答と項目の ID を含むので、接続のエポックだけを足す。
func (s *stage) sent(ctx context.Context, frame types.AudioFrame) {
	if frame.End {
		delete(s.pendingOutput, frame.ItemID)
		return
	}
	if frame.ItemID == "" {
		return
	}
	item := s.items[frame.ItemID]
	if item == nil || frame.GenerationID != item.generation {
		return
	}
	if !item.usageSent {
		item.usageSent = true
		s.cfg.Usage.Output(frame.ItemID, item.usageOrigin, item.usageFollowup)
	}
	if frame.Final {
		item.sent += frame.Text
		label := "AI"
		switch item.responseAuthor {
		case types.ResponseAuthorRealtime:
			label = "会話AI"
		case types.ResponseAuthorBrain:
			label = "頭脳AI"
		}
		record := types.ConversationRecord{ID: fmt.Sprintf("%d/%s", s.epoch, frame.SegmentID), Role: types.RoleAgent, Title: label + ": " + frame.Text, Text: frame.Text, GenerationID: item.generation, Source: types.RealtimeSource, ResponseAuthor: item.responseAuthor, CreatedAt: time.Now()}
		if item.responseAuthor == types.ResponseAuthorBrain && item.usageOrigin != "" {
			record.Metadata = map[string]any{types.BrainReplyIDMetadataKey: item.usageOrigin}
		}
		s.saveRecord(ctx, types.ConversationInput{Record: record, ConversationFlags: types.ConversationFlags{UserAlreadyKnows: true}})
	}
}

// maybeRespond は、送れる状態なら、ためている応答依頼の先頭を1件送る。
// 接続の完了など、送れない理由が解けるイベントのたびに呼ぶ。
func (s *stage) maybeRespond(ctx context.Context) {
	if !s.ready || s.speaking || s.awaitingInputCommit != "" || len(s.repairs) > 0 {
		return
	}
	// ターンの外の発話は、処理中のユーザーの発話や読み上げを新しい世代で追い越さない。
	// 待たせた通知の後ろに、今の会話への返答があればその返答を先に出す。
	holdExternal := s.voiceCurrent() && !s.voice.done || s.voiceDelivery != "" || s.hasPendingOutput()
	index := -1
	s.pendingRequests = slices.DeleteFunc(s.pendingRequests, func(req types.ResponseRequest) bool {
		return req.Text == "" || !req.NewGeneration && !s.cfg.Generation.IsCurrent(req.GenerationID)
	})
	for i, req := range s.pendingRequests {
		if !req.NewGeneration || !holdExternal {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	// 旧応答の未送信テキストを補正し、APIの反映通知が届くまで次の生成を始めない。
	if s.repairInterrupted() {
		return
	}
	s.flushExternal()
	req := s.pendingRequests[index]
	if req.Wake && s.cfg.WakeMode != nil && s.cfg.WakeMode.Wake().Awake {
		// リマインダーへの返事を受け付ける。待機中に期限が切れないよう、発話を始めるここで起こす。
		// 既に半覚醒でも、今回の話しかけから継続時間を数え直す。
		s.awake = true
		s.emit(ctx, types.EventConversationActive{Source: req.UsageSource, RecordID: req.UsageInputID})
	}
	s.pendingRequests = slices.Delete(s.pendingRequests, index, index+1)
	gen := req.GenerationID
	if req.NewGeneration {
		change, _ := s.controller.Start("response/" + uuid.NewString())
		s.emit(ctx, types.EventGenerationChanged{GenerationChanged: change})
		gen = change.GenerationID
	}
	if req.Reference != "" {
		// 補足はユーザーの新しい入力ではなく、今の会話だけで使う。
		s.addAssistantText("補足（読み上げない）: " + req.Reference)
	}
	s.speak(ctx, gen, req)
	s.maybeRespond(ctx)
}

// repairInterrupted は、世代が進んで読み上げきれなかった応答の item を、話した分だけに直す。直す依頼を送ったら true を返す。
func (s *stage) repairInterrupted() bool {
	repaired := false
	for _, id := range s.itemOrder {
		item := s.items[id]
		if item == nil {
			continue
		}
		if item.generation >= s.cfg.Generation.Current() || sameSpokenText(item.generated, item.sent) {
			continue
		}
		s.sendNotice(time.Now(), unreadNotice(item))
		replacement := "item_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:24]
		previous := s.previous[id]
		if previous == "" {
			previous = "root"
		}
		text := item.sent
		if text == "" {
			text = "[この応答は読み上げ前に中断された]"
		} else {
			text += " [ここで発話が中断された]"
		}
		s.repairs[id] = true
		s.repairs[replacement] = true
		s.transport.send(map[string]any{"type": "conversation.item.delete", "item_id": id})
		s.transport.send(map[string]any{"type": "conversation.item.create", "previous_item_id": previous, "item": map[string]any{"id": replacement, "type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": text}}}})
		// 古いIDへの補正を重複しない。後着送信実績との微小な時間差は許容する。
		delete(s.items, id)
		s.previous[replacement] = previous
		for next, prev := range s.previous {
			if prev == id {
				s.previous[next] = replacement
			}
		}
		repaired = true
	}
	return repaired
}
func encodeAudio(pcm []byte) string { return base64.StdEncoding.EncodeToString(pcm) }

// 文章分割で読み飛ばした空白は、読み上げの欠落とみなさない。
func sameSpokenText(a, b string) bool {
	normalize := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, s)
	}
	return normalize(a) == normalize(b)
}

// playbackNotice は、候補生成が割り込み判定より先でも、送り終えた欠片と未読本文を区別できるようにする。
func (s *stage) playbackNotice() string {
	var notices []string
	for _, id := range s.itemOrder {
		if item := s.items[id]; item != nil && s.pendingOutput[id] && !sameSpokenText(item.generated, item.sent) {
			notices = append(notices, unreadNotice(item))
		}
	}
	return strings.Join(notices, "\n")
}

func unreadNotice(item *assistantItem) string {
	return "読み上げの進捗です。新しい依頼ではありません。同じ本文の古い進捗より、この進捗を優先してください。\n" +
		"送り終えた欠片: " + item.sent + "\n" +
		"未読本文（途中で止めた欠片の先頭から）: " + unreadText(item.generated, item.sent)
}

// unreadText は、分割時に除かれた空白を読み飛ばし、送信完了した欠片の後ろを元の本文から取り出す。
func unreadText(generated, sent string) string {
	rest := generated
	for _, r := range sent {
		if unicode.IsSpace(r) {
			continue
		}
		rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
		_, size := utf8.DecodeRuneInString(rest)
		rest = rest[size:]
	}
	return strings.TrimLeftFunc(rest, unicode.IsSpace)
}

func (s *stage) observeResponse(e serverEvent) {
	id := e.Response.Metadata["voice_request"]
	if id == "" || e.Response.ID == "" {
		return
	}
	// 話すかどうかで捨てた生成も、APIが使用量を返したなら集計する。
	status, class := "failed", aiusage.Mixed
	switch e.Response.Status {
	case "cancelled", "incomplete":
		status = e.Response.Status
	case "completed":
		v, err := voiceResult(e)
		if err != nil {
			status = "invalid"
		} else {
			class = aiusage.Ordinary
			switch {
			case v.transcript == "":
				status = "empty"
			case v.delegate:
				status = "delegated"
			case v.reply == "":
				status = "no_reply"
			default:
				status = "completed"
			}
		}
	}
	var u *aiusage.Usage
	if e.Response.Usage != nil {
		u = &e.Response.Usage.Usage
	}
	endpoint := s.cfg.Endpoint
	if endpoint == "" {
		endpoint = "wss://api.openai.com/v1/realtime"
	}
	model := e.Response.Model
	if model == "" {
		model = s.cfg.Model
	}
	s.cfg.Usage.Finish(aiusage.Call{ID: id, ProviderID: e.Response.ID, AI: aiusage.Realtime, Model: model, Class: class, Status: status, Usage: u, Standard: aiusage.StandardEndpoint(endpoint)})
}
