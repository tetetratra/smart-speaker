package realtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/openaiapi"
	"github.com/tetetratra/smart-speaker/internal/types"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type serverEvent struct {
	Type                         string `json:"type"`
	ItemID                       string `json:"item_id"`
	ResponseID                   string `json:"response_id"`
	PreviousItemID               string `json:"previous_item_id"`
	Delta, Text, Name, Arguments string
	CallID                       string `json:"call_id"`
	Item                         struct {
		ID, Type, Role, Text string
		// Phase は、応答の item が前置き（commentary）か最終回答（final_answer）か。
		Phase string `json:"phase"`
	} `json:"item"`
	Response struct {
		ID, Status    string
		StatusDetails struct {
			Error *openaiapi.Error `json:"error"`
		} `json:"status_details"`
		Metadata map[string]string
		Output   []struct {
			ID, Type, Text  string
			Name, Arguments string
			// Phase は、応答の item が前置き（commentary）か最終回答（final_answer）か。
			Phase   string `json:"phase"`
			Content []struct{ Text string }
		}
		Usage *usage
	} `json:"response"`
	Error openaiapi.Error `json:"error"`
}

func (s *stage) serverEvent(ctx context.Context, data []byte) {
	var e serverEvent
	if json.Unmarshal(data, &e) != nil {
		return
	}
	if s.refreshWakeMode(ctx) {
		return
	}
	s.refreshWakeConversation()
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
		s.started = time.Now()
		s.connecting = false
		// 振り分けが Realtime と同じ範囲（今のセッションのやりとり）を読めるよう、セッションの始まりを履歴に残す。画面には出さない。
		s.saveRecord(ctx, types.ConversationRecord{ID: fmt.Sprintf("%d/session", s.epoch), Role: types.RoleSystem, Text: "[音声AIの会話セッションを開始]", Source: types.SessionStartSource, CreatedAt: s.started}, true)
		for _, pcm := range s.pendingAudio {
			if s.wakeGated {
				break
			}
			s.transport.send(map[string]any{"type": "input_audio_buffer.append", "audio": encodeAudio(pcm)})
		}
		s.pendingAudio = nil
		s.status(ctx, "connected", "")
		s.flushExternal()
		s.maybeRespond(ctx)
	case "input_audio_buffer.speech_started":
		s.awaitingInputCommit = e.ItemID
		s.speaking = true
		// 相槌かもしれないので、世代は進めずに読み上げを止めるだけにする。割り込みと判定されたら、会話の流れが世代を進める。
		s.cfg.Pause.SpeechStarted()
		if _, ok := s.userGenerations[e.ItemID]; !ok {
			s.userGenerations[e.ItemID] = s.cfg.Generation.Current()
		}
		// 読み上げきれていない応答があれば、話している途中で止めたことを発話の記録に残し、振り分けに伝える。
		if s.hasPendingOutput() {
			s.pausedSpeech[e.ItemID] = true
		}
		s.emit(ctx, types.EventSpeechStart{})
	case "input_audio_buffer.speech_stopped":
		s.speaking = false
		s.cfg.Pause.SpeechStopped(playbackpause.AutoResumeAfter)
		s.emit(ctx, types.EventSpeechEnd{})
	case "input_audio_buffer.committed":
		if s.awaitingInputCommit == e.ItemID {
			s.awaitingInputCommit = ""
		}
		// 応答はここでは始めない。会話の流れに発話の確定を知らせ、候補を作るかどうかと、どう応答するかは会話の流れが決める。
		s.transcribe(e.ItemID)
		if gen, ok := s.userGenerations[e.ItemID]; ok && e.ItemID != "" {
			s.emit(ctx, types.EventUtteranceCommitted{UtteranceCommitted: types.UtteranceCommitted{UtteranceID: s.recordID(e.ItemID), GenerationID: gen}})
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
		// 書き起こしと候補の応答は会話の外で作るので、生成中の応答としては扱わない。
		if e.Response.Metadata[transcriptMetadataKey] != "" || e.Response.Metadata[candidateKindKey] != "" {
			return
		}
		gen64, err := strconv.ParseUint(e.Response.Metadata["generation"], 10, 64)
		if err != nil {
			s.status(ctx, "error", "応答の世代情報を確認できませんでした")
			return
		}
		s.responses[e.Response.ID] = &response{generation: types.GenerationID(gen64), items: map[string]bool{}}
		s.active = e.Response.ID
		for id := range s.externalRequested {
			delete(s.externalPending, id)
			delete(s.externalRecords, id)
		}
		s.externalRequested = nil
		order := s.externalOrder[:0]
		for _, id := range s.externalOrder {
			if _, ok := s.externalRecords[id]; ok {
				order = append(order, id)
			}
		}
		s.externalOrder = order
	case "response.output_item.added":
		// Realtime は1回の応答で、前置き（commentary）と最終回答（final_answer）に同じ文を出すことがある。
		// 一方で、一次応答のように前置きだけを返すこともあるので、前置きはすぐには読み上げず取っておき、
		// 同じ応答に最終回答が来なかったときだけ、応答の終わり（response.done）で読み上げる。
		r := s.responses[e.ResponseID]
		if r == nil || e.Item.Type != "message" {
			return
		}
		if e.Item.Phase == "commentary" {
			s.commentary[e.Item.ID] = true
			r.commentary = append(r.commentary, &commentaryItem{id: e.Item.ID})
		} else {
			r.final = true
		}
	case "response.output_text.delta":
		r := s.responses[e.ResponseID]
		if r == nil {
			return
		}
		if s.commentary[e.ItemID] {
			if c := r.commentaryItem(e.ItemID); c != nil {
				c.text += e.Delta
			}
			return
		}
		s.outputText(ctx, r, e.ResponseID, e.ItemID, e.Delta)
	case "response.output_text.done":
		r := s.responses[e.ResponseID]
		if r == nil {
			return
		}
		if s.commentary[e.ItemID] {
			if c := r.commentaryItem(e.ItemID); c != nil && e.Text != "" {
				c.text = e.Text
			}
			return
		}
		s.outputDone(ctx, r, e.ResponseID, e.ItemID, e.Text)
	case "response.done":
		if e.Response.Status == "failed" {
			if e.Response.StatusDetails.Error != nil {
				s.recordAPIError(ctx, e.Response.StatusDetails.Error)
			} else {
				s.recordAPIError(ctx, fmt.Errorf("Realtime API: response status=failed"))
			}
		}
		logUsage(e.Response.Usage)
		if itemID := e.Response.Metadata[transcriptMetadataKey]; itemID != "" {
			s.transcribed(ctx, itemID, e.Response.Status, e)
			return
		}
		if kind := e.Response.Metadata[candidateKindKey]; kind != "" {
			s.candidateDone(ctx, e.Response.Metadata[candidateUtteranceKey], types.CandidateKind(kind), e)
			return
		}
		// 最終回答がなく前置きだけだった応答は、取っておいた前置きを読み上げる。
		if r := s.responses[e.Response.ID]; r != nil && !r.final {
			for _, c := range r.commentary {
				if c.text == "" {
					continue
				}
				delete(s.commentary, c.id)
				s.outputText(ctx, r, e.Response.ID, c.id, c.text)
				s.outputDone(ctx, r, e.Response.ID, c.id, c.text)
			}
		}
		if s.active == e.Response.ID {
			s.active = ""
		}
		s.maybeRespond(ctx)
	case "error":
		s.apiError(ctx, &e.Error)
	}
}

// transcriptMetadataKey は、書き起こしの応答の metadata で、書き起こす発話の item ID を入れるキー。
const transcriptMetadataKey = "transcript_item"

// transcribeInstructions は、書き起こしの応答への指示。
const transcribeInstructions = "これは、日本語で話しかけられる家庭用の音声アシスタントとユーザーの会話です。直前のアシスタントの発話は聞き取りの参考にするだけで、書き起こしには含めないでください。ユーザーの音声の発話を、聞こえたとおりに、言い換えずに書き起こしてください。返事はせず、書き起こした文だけを出力してください。人の声が聞き取れないときは何も出力しないでください。"

// transcribe は、確定したユーザーの音声を、会話の外の応答（conversation: none）で Realtime 自身に書き起こさせる。
// 応答に使うのと同じモデルが聞いた内容を記録に残すため、別の文字起こしモデルは使わない。
// 音声だけでは雑音の中の短い返事を聞き取りにくい。直前に端末へ送り終えた一区切りだけを添え、
// 通知や未読の文章を今回のユーザーの発話と取り違えないよう、入力を明示する。
// 会話の外の応答は、生成中の応答があっても並行して作れる。
func (s *stage) transcribe(itemID string) {
	if _, ok := s.userGenerations[itemID]; !ok || itemID == "" {
		return
	}
	var input []any
	if s.lastSpoken.Text != "" && time.Since(s.lastSpoken.CreatedAt) < quietFor {
		input = append(input, map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": s.lastSpoken.Text}}})
	}
	input = append(input, map[string]any{"type": "item_reference", "id": itemID})
	s.transport.send(map[string]any{"type": "response.create", "response": map[string]any{
		"conversation": "none", "output_modalities": []string{"text"}, "instructions": transcribeInstructions,
		"input":    input,
		"metadata": map[string]string{transcriptMetadataKey: itemID},
	}})
}

// transcribed は、書き起こしの応答の結果を、ユーザーの発話の記録にする。
func (s *stage) transcribed(ctx context.Context, itemID, status string, e serverEvent) {
	gen, ok := s.userGenerations[itemID]
	if !ok {
		return
	}
	if status != "completed" {
		s.status(ctx, "error", "入力の書き起こしに失敗しました。音声による会話は継続します。")
		return
	}
	var text strings.Builder
	for _, out := range e.Response.Output {
		for _, part := range out.Content {
			text.WriteString(part.Text)
		}
	}
	record := types.ConversationRecord{ID: s.recordID(itemID), Role: types.RoleUser, Text: strings.TrimSpace(text.String()), GenerationID: gen, Source: types.RealtimeSource, CreatedAt: time.Now()}
	if s.pausedSpeech[itemID] {
		record.Metadata = map[string]any{types.SpeechPausedMetadataKey: true}
	}
	// 書き起こしが空でなければ、記録係から画面にも送られる（チャット欄に出る）。
	s.saveRecord(ctx, record, record.Text == "")
}

// candidateKindKey・candidateUtteranceKey は、候補の応答の metadata で、候補の種類と、どの発話への候補かを入れるキー。
const (
	candidateKindKey      = "candidate_kind"
	candidateUtteranceKey = "candidate_utterance"
)

// makeCandidates は、判定の前に応答の候補を、会話の外の応答（conversation: none）で作らせる。
// どの候補を作るか、どれを使うかは会話の流れが決める。ここでは頼まれたとおりに作り、できあがった文章を返すだけにする。
// 会話の外の応答は、書き起こしや生成中の応答と並行して作れる（実 API で確認済み）。
const executionHandoff = "handoff_unexecuted_request"

func (s *stage) makeCandidates(ctx context.Context, req types.ResponseCandidatesRequest) {
	if !s.ready || s.transport == nil {
		for _, c := range req.Candidates {
			s.emit(ctx, types.EventResponseCandidate{ResponseCandidateResult: types.ResponseCandidateResult{UtteranceID: req.UtteranceID, Kind: c.Kind}})
		}
		return
	}
	// 遮られた応答を話した分だけに直し、届いている外部の記録を足してから作らせる。候補が実際と違う会話を読まないようにするため。
	// サーバーは届いた順にイベントを処理するので、直し終わりを待たずに頼んでよい。
	s.repairInterrupted()
	s.flushExternal()
	// 日時の知らせは、ふつうの応答と同じく会話の末尾に足す。候補ごとに instructions を変えるとキャッシュが効かなくなるため、
	// instructions を変えるのは、この候補だけへの指示（Notice）がある候補だけにする。
	s.sendNotice(time.Now(), s.playbackNotice())
	for _, c := range req.Candidates {
		response := map[string]any{"conversation": "none", "output_modalities": []string{"text"},
			"metadata": map[string]string{candidateKindKey: string(c.Kind), candidateUtteranceKey: req.UtteranceID}}
		if c.Kind == types.CandidateRespond {
			// この候補の結果にだけ印を付ける。実行するツールではない。
			response["tools"] = []map[string]any{{"type": "function", "name": executionHandoff,
				"description": "ユーザーから頼まれた操作・取得を、会話AIに必要な機能がなく実行できない場合だけ、この印を付けます。通常の質問、依頼がない場合、許可がない場合やポリシー上対応できない場合には使わないでください。",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}}}
		}
		// ほかの候補も同じ会話を読むので、この候補だけへの指示は会話に足さず、instructions に足して渡す。
		if notice := strings.TrimSpace(c.Notice); notice != "" {
			response["instructions"] = s.cfg.Instructions + "\n\n## この応答だけへの指示\n" + notice
		}
		s.transport.send(map[string]any{"type": "response.create", "response": response})
		s.candidatesInFlight[req.UtteranceID+"\x00"+string(c.Kind)] = types.ResponseCandidateResult{UtteranceID: req.UtteranceID, Kind: c.Kind}
	}
}

// candidateDone は、できあがった候補の文章を会話の流れへ返す。
// Realtime は前置き（commentary）と最終回答（final_answer）に同じ文を出すことがあるので、最終回答があればそれだけを使う。
func (s *stage) candidateDone(ctx context.Context, utteranceID string, kind types.CandidateKind, e serverEvent) {
	key := utteranceID + "\x00" + string(kind)
	_, requested := s.candidatesInFlight[key]
	delete(s.candidatesInFlight, key)
	var final, commentary strings.Builder
	handoff := false
	for _, out := range e.Response.Output {
		if requested && kind == types.CandidateRespond && out.Type == "function_call" && out.Name == executionHandoff {
			var args map[string]json.RawMessage
			if json.Unmarshal([]byte(out.Arguments), &args) == nil && args != nil && len(args) == 0 {
				handoff = true
			}
		}
		target := &final
		if out.Phase == "commentary" {
			target = &commentary
		}
		for _, part := range out.Content {
			target.WriteString(part.Text)
		}
	}
	text := strings.TrimSpace(final.String())
	if text == "" {
		text = strings.TrimSpace(commentary.String())
	}
	handoff = handoff && e.Response.Status == "completed"
	ok := e.Response.Status == "completed" && (text != "" || handoff)
	s.emit(ctx, types.EventResponseCandidate{ResponseCandidateResult: types.ResponseCandidateResult{UtteranceID: utteranceID, Kind: kind, Text: text, OK: ok, Handoff: handoff}})
}

// failCandidates は、接続を閉じて届かなくなった候補を、作れなかったものとして会話の流れへ返す。
// 返さないと、会話の流れが候補を待ったまま止まるため。
func (s *stage) failCandidates(ctx context.Context) {
	for key, result := range s.candidatesInFlight {
		delete(s.candidatesInFlight, key)
		s.emit(ctx, types.EventResponseCandidate{ResponseCandidateResult: result})
	}
}

// speak は、渡された文章（先に作っておいた候補）を assistant の item として会話に足し、その item の ID で読み上げへ流す。
// 読み上げ済みの記録や、遮られたときの修復は、ふつうの応答と同じくこの ID で扱える。
func (s *stage) speak(ctx context.Context, gen types.GenerationID, text, playbackReplyID string) {
	id := s.addAssistantText(text)
	s.items[id] = &assistantItem{generation: gen, generated: text, playbackReplyID: playbackReplyID}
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

// outputText は応答の文章の差分を読み上げへ流し、読み上げ前に止めたときの補正に使えるよう覚えておく。
func (s *stage) outputText(ctx context.Context, r *response, responseID, itemID, delta string) {
	item := s.items[itemID]
	if item == nil {
		item = &assistantItem{generation: r.generation}
		s.items[itemID] = item
		s.itemOrder = append(s.itemOrder, itemID)
	}
	s.pendingOutput[itemID] = true
	r.items[itemID] = true
	item.generated += delta
	s.emit(ctx, types.EventResponseText{ResponseText: types.ResponseText{GenerationID: r.generation, ResponseID: responseID, ItemID: itemID, Text: delta}})
}

// outputDone は応答の文章の終わりを読み上げへ知らせる。
func (s *stage) outputDone(ctx context.Context, r *response, responseID, itemID, text string) {
	if item := s.items[itemID]; item != nil && text != "" {
		item.generated = text
	}
	s.emit(ctx, types.EventResponseText{ResponseText: types.ResponseText{GenerationID: r.generation, ResponseID: responseID, ItemID: itemID, Done: true}})
}

// interruptedText は、モデルの発話がユーザーに遮られたことを履歴に残す記録の本文。
// 割り込みかどうかは振り分けの結果で決まるので、この記録は遮ったユーザーの発話の記録より後ろに並ぶ。
const interruptedText = "[ユーザーが話す前のアシスタントの発話は、途中で遮られていました]"

// recordInterruption は、世代 generation の応答に送り終えていない文章があれば、遮られたことを1件記録する。
// 会話の流れが割り込みと判定して世代を進めた直後に呼ぶ。遮ったのはユーザー自身なので、画面には出さない。
func (s *stage) recordInterruption(ctx context.Context, generation types.GenerationID) {
	for _, id := range s.itemOrder {
		item := s.items[id]
		if item == nil || item.generation != generation || !s.pendingOutput[id] || sameSpokenText(item.generated, item.sent) {
			continue
		}
		s.saveRecord(ctx, types.ConversationRecord{ID: fmt.Sprintf("%d/%s/interrupted", s.epoch, id), Role: types.RoleSystem, Text: interruptedText, GenerationID: generation, Source: types.RealtimeSource, CreatedAt: time.Now()}, true)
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
	if frame.Final {
		item.sent += frame.Text
		s.lastSpoken = types.ConversationRecord{ID: fmt.Sprintf("%d/%s", s.epoch, frame.SegmentID), Role: types.RoleAgent, Text: frame.Text, GenerationID: item.generation, Source: types.RealtimeSource, CreatedAt: time.Now()}
		s.saveRecord(ctx, s.lastSpoken, true)
	}
}

// maybeRespond は、送れる状態なら、ためている応答依頼の先頭を1件送る。
// 応答の終わり（response.done）や接続の完了など、送れない理由が解けるイベントのたびに呼ぶ。
func (s *stage) maybeRespond(ctx context.Context) {
	// ユーザーが話し足して世代が進んだら、その前のターンの依頼は送らない。ターンの外の依頼（NewGeneration）は捨てない。
	for len(s.pendingRequests) > 0 && !s.pendingRequests[0].NewGeneration && !s.cfg.Generation.IsCurrent(s.pendingRequests[0].GenerationID) {
		s.pendingRequests = s.pendingRequests[1:]
	}
	if !s.ready || len(s.pendingRequests) == 0 || s.speaking || s.awaitingInputCommit != "" || s.active != "" || len(s.repairs) > 0 {
		return
	}
	// ターンの外の発話は、読み上げ中の応答を新しい世代で止めてしまわないよう、読み上げが終わってから始める。
	if s.pendingRequests[0].NewGeneration && s.hasPendingOutput() {
		return
	}
	// 旧応答の未送信テキストを補正し、APIの反映通知が届くまで次の生成を始めない。
	if s.repairInterrupted() {
		return
	}
	s.flushExternal()
	req := s.pendingRequests[0]
	if req.Wake && s.cfg.WakeMode != nil && s.cfg.WakeMode.Wake().Awake {
		// リマインダーへの返事を受け付ける。待機中に期限が切れないよう、発話を始めるここで起こす。
		// 既に半覚醒でも、今回の話しかけから継続時間を数え直す。
		s.awake = true
		s.emit(ctx, types.EventConversationActive{})
	}
	s.pendingRequests = s.pendingRequests[1:]
	gen := req.GenerationID
	if req.NewGeneration {
		change, _ := s.controller.Start("response/" + uuid.NewString())
		s.emit(ctx, types.EventGenerationChanged{GenerationChanged: change})
		gen = change.GenerationID
	}
	// 完成した文章は作り手によらず同じ入口で、会話への追加と読み上げを行う。
	if req.Text != "" {
		if req.Reference != "" {
			// 補足はユーザーの新しい入力ではなく、今の会話だけで使う。
			s.addAssistantText("補足（読み上げない）: " + req.Reference)
		}
		s.speak(ctx, gen, req.Text, req.PlaybackReplyID)
		s.maybeRespond(ctx)
		return
	}
	s.externalRequested = make(map[string]bool, len(s.externalPending))
	for id := range s.externalPending {
		if s.externalApplied[id] {
			s.externalRequested[id] = true
		}
	}
	response := map[string]any{"output_modalities": []string{"text"}, "metadata": map[string]string{"generation": strconv.FormatUint(uint64(gen), 10)}}
	s.sendNotice(time.Now(), strings.TrimSpace(req.Notice+"\n"+s.playbackNotice()))
	s.transport.send(map[string]any{"type": "response.create", "response": response})
	// response.createdを受信するまでの二重開始を防ぐ。
	s.active = "pending"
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
