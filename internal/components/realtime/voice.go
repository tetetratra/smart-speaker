package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tetetratra/smart-speaker/internal/types"
)

const voiceResultFunction = "return_voice_turn"

const voiceInstructions = `## 今回の音声
直近に確定したユーザーの音声だけを対象として、return_voice_turn を一度呼んで結果を返してください。過去の音声や文章は理解の参考にするだけで、今回の発話と取り違えないでください。
今回のユーザーの発話を聞き取れたら、まずその言葉を言い換えずに transcript に書いてください。引き継ぐときは、その transcript が元の依頼として頭脳AIに渡ります。一次応答を書く場合も transcript を空にしないでください。アシスタントの読み上げ、テレビや周囲の声、物音を混ぜないでください。聞き取れるユーザーの発話がなければ、transcript と reply は空文字、delegate_to_brain は false です。
reply はユーザーにそのまま聞かせる文です。

## その場で答えるか、引き継ぐか
- 確かな基本知識か、この会話AIに渡っている情報だけで、自信を持って短く答えられるときだけ reply に答えを書き、delegate_to_brain は false にします。
- 答えに自信がない、必要な情報が手元にない、履歴・画像・資料・現在の情報の確認やツール操作が要るときは、delegate_to_brain を true にします。reply は「確認してみるね」のような短い一次応答にとどめ、結果を約束したり、見た・調べた・操作したと言ったりしないでください。この会話AIに保存済みの画像が見えていない、使う機能が手元にないというだけで「できない」と会話を終えないでください。
- 許可や安全上の制約で依頼に対応できないと分かっているときに、その制約を回避するために委譲してはいけません。情報や機能が手元に足りないこととは区別してください。

その場で答える例（false）：
- 「おはよう」→「おはよう。」
- 「ありがとう」→「どういたしまして。」
- 「2足す3は？」→「5だよ。」
- 「水って英語で何て言うの？」→「waterだよ。」
- 「今の一文、もう一回」→ 手元にある読み上げ本文なら、そのまま繰り返すか再開する。

確認して引き継ぐ例（true）：
- 「さっき送った画像について詳しく教えて」→ transcript は「さっき送った画像について詳しく教えて」、reply は「確認してみるね」、delegate_to_brain は true。
- 「前に話したあの本、タイトル何だっけ？」→ 手元にない会話の記録を確認する必要がある。
- 「明日の天気を教えて」→ 最新の予報を調べる必要がある。
- 「部屋の照明を消して」→ ツールで操作する必要がある。
- 「このPDFの次のページを音読して」→ まだ手元にない箇所を確認する必要がある。

## 返答を求めていない音声
止めてある読み上げや、まだ用意中の答えがあるとき、新しい依頼や話題を含まない相槌や話し始めの断片には応答せず、reply は空文字、delegate_to_brain は false にしてください。以前の返答が質問や操作の提案だったときの短い返事は単なる相槌ではありません。求められた行為に応じて答えるか委譲してください。
前の会話から時間が空いたあとで、明確な呼びかけや依頼でない独り言、または宛先が判断できない短い発話は、返答や委譲をしません。ただし、アシスタントが直前にした質問・提案への返事は独り言とみなしません。
ユーザーが返答を求めず、今の読み上げを続けてよい場合には、聞こえた発話だけを記録し、reply は空文字、delegate_to_brain は false にしてください。`

type voiceTurn struct {
	itemID, requestID, responseID string
	ctx                           context.Context
	cancel                        context.CancelFunc
	generation                    types.GenerationID
	peerID                        string
	selectionRevision             uint64
	paused, done                  bool
	requestedAt                   time.Time
	external                      []string
}

func (s *stage) cancelVoice() {
	if s.voice != nil {
		s.voice.cancel()
		s.voice = nil
	}
}

func (s *stage) requestVoiceReply() {
	p := s.voice
	if p == nil || !s.ready || s.transport == nil {
		return
	}
	s.repairInterrupted()
	s.flushExternal()
	p.external = append(p.external, s.externalOrder...)
	p.requestID = uuid.NewString()
	p.requestedAt = time.Now()
	s.sendNotice(p.requestedAt, strings.TrimSpace(s.voiceNotes(p)+"\n"+s.playbackNotice()))
	// 返答の引数を受け取るだけなので、関数は実行せず、ツールの結果もモデルへ返さない。
	// 既存の会話を入力に使い、返った関数呼び出し自体は会話に追加しない。読み上げる文だけを後から足す。
	s.transport.send(map[string]any{"type": "response.create", "response": map[string]any{
		"conversation": "none", "output_modalities": []string{"text"},
		"instructions": s.cfg.Instructions + "\n\n" + voiceInstructions,
		"metadata":     map[string]string{"voice_request": p.requestID, "voice_item": p.itemID},
		"tool_choice":  map[string]string{"type": "function", "name": voiceResultFunction},
		"tools": []map[string]any{{
			"type": "function", "name": voiceResultFunction,
			"description": "今回の確定音声の書き起こし・返答文・委譲の要否を返します。",
			"parameters": map[string]any{
				"type": "object", "additionalProperties": false,
				"properties": map[string]any{
					"transcript":        map[string]string{"type": "string"},
					"reply":             map[string]string{"type": "string"},
					"delegate_to_brain": map[string]string{"type": "boolean"},
				},
				"required": []string{"transcript", "reply", "delegate_to_brain"},
			},
		}},
	}})
}

func (s *stage) voiceNotes(p *voiceTurn) string {
	var notes []string
	if p.paused {
		notes = append(notes, "[このユーザーの話し始めで、アシスタントの読み上げを一時停止しました]")
	}
	if s.cfg.WakeMode == nil || !s.cfg.WakeMode.Snapshot().Awake {
		if s.lastTalk.IsZero() {
			notes = append(notes, "[前のやりとりから時間が空いています]")
		} else if elapsed := p.requestedAt.Sub(s.lastTalk); elapsed >= s.cfg.QuietAfter {
			notes = append(notes, fmt.Sprintf("[前のやりとりから%d分空いています]", int(elapsed.Minutes())))
		}
	}
	return strings.Join(notes, "\n")
}

func (s *stage) voiceCurrent() bool {
	p := s.voice
	if p == nil || s.wakeGated || s.clearing > 0 || !s.cfg.Generation.IsCurrent(p.generation) {
		return false
	}
	if s.cfg.Display != nil {
		peerID, rev := s.cfg.Display.ActiveSelection()
		return peerID == p.peerID && rev == p.selectionRevision
	}
	return true
}

func (s *stage) matchesVoice(e serverEvent) bool {
	if !s.voiceCurrent() {
		return false
	}
	p := s.voice
	return !p.done && p.requestID != "" && e.Response.ID != "" &&
		e.Response.Metadata["voice_request"] == p.requestID && e.Response.Metadata["voice_item"] == p.itemID
}

func (s *stage) voiceResponseCreated(e serverEvent) {
	if !s.matchesVoice(e) || s.voice.responseID != "" {
		return
	}
	s.voice.responseID = e.Response.ID
	// 新しい情報は応答に届いた時点で引き渡し済みとし、再接続まで持ち越さない。
	for _, id := range s.voice.external {
		delete(s.externalRecords, id)
	}
	order := s.externalOrder[:0]
	for _, id := range s.externalOrder {
		if _, ok := s.externalRecords[id]; ok {
			order = append(order, id)
		}
	}
	s.externalOrder = order
	s.voice.external = nil
}

func (s *stage) voiceResponseDone(ctx context.Context, e serverEvent) {
	if !s.matchesVoice(e) || s.voice.responseID != e.Response.ID {
		return
	}
	p := s.voice
	p.done = true
	result, err := voiceResult(e)
	if err != nil {
		log.Printf("Realtime: 音声応答 検証失敗 status=%s 所要=%s", e.Response.Status, time.Since(p.requestedAt).Round(time.Millisecond))
		s.cfg.Pause.Resume()
		if e.Response.Status != "cancelled" {
			s.recordAPIError(ctx, err)
		}
		return
	}
	log.Printf("Realtime: 音声応答 transcript=%t reply=%t delegate=%t 所要=%s", result.transcript != "", result.reply != "", result.delegate, time.Since(p.requestedAt).Round(time.Millisecond))
	if result.transcript == "" {
		s.cfg.Pause.Resume()
		return
	}
	recordID := s.recordID(p.itemID)
	if result.reply != "" || result.delegate {
		// 通知などの応答で先に世代を進めると、会話の進行へ配送中の返答が古いものとして捨てられる。
		s.voiceDelivery = recordID
	}
	// 書き起こしを先に保存する。返答文や委譲の印は記録に混ぜず、一緒に会話の進行に渡す。
	s.emit(ctx, types.EventConversationInput{ConversationInput: types.ConversationInput{
		Record: types.ConversationRecord{ID: recordID, Role: types.RoleUser, Text: result.transcript,
			GenerationID: p.generation, Source: types.RealtimeSource, CreatedAt: time.Now()},
		ModelAlreadyKnows: true,
		VoiceReply:        &types.VoiceReply{Text: result.reply, DelegateToBrain: result.delegate, Context: p.ctx},
	}})
}

type voiceFields struct {
	transcript, reply string
	delegate          bool
}

func voiceResult(e serverEvent) (voiceFields, error) {
	if e.Response.Status != "completed" {
		if e.Response.StatusDetails.Error != nil {
			return voiceFields{}, e.Response.StatusDetails.Error
		}
		return voiceFields{}, fmt.Errorf("Realtimeの音声応答が完了しませんでした（%s）", e.Response.Status)
	}
	var args string
	found := false
	for _, item := range e.Response.Output {
		if item.Type != "function_call" {
			for _, part := range item.Content {
				if part.Type == "refusal" {
					return voiceFields{}, fmt.Errorf("Realtimeの音声応答に拒否が含まれています")
				}
			}
			continue
		}
		if found || item.Name != voiceResultFunction || (item.Status != "" && item.Status != "completed") {
			return voiceFields{}, fmt.Errorf("Realtimeの音声応答に不正な関数呼び出しがあります")
		}
		args, found = item.Arguments, true
	}
	return parseVoiceFields(args)
}

// JSONの同じキーが複数あった場合に最後の値で上書きされないよう、全フィールドを一度ずつ読む。
func parseVoiceFields(args string) (voiceFields, error) {
	bad := fmt.Errorf("Realtimeの音声応答に必要な3項目が正しくありません")
	var result voiceFields
	decoder := json.NewDecoder(strings.NewReader(args))
	if tok, err := decoder.Token(); err != nil || tok != json.Delim('{') {
		return result, bad
	}
	seen := map[string]bool{}
	for decoder.More() {
		tok, err := decoder.Token()
		key, ok := tok.(string)
		if err != nil || !ok || seen[key] {
			return result, bad
		}
		seen[key] = true
		value, err := decoder.Token()
		if err != nil {
			return result, bad
		}
		switch key {
		case "transcript":
			result.transcript, ok = value.(string)
		case "reply":
			result.reply, ok = value.(string)
		case "delegate_to_brain":
			result.delegate, ok = value.(bool)
		default:
			ok = false
		}
		if !ok {
			return result, bad
		}
	}
	if tok, err := decoder.Token(); err != nil || tok != json.Delim('}') || len(seen) != 3 {
		return result, bad
	}
	if _, err := decoder.Token(); err != io.EOF {
		return result, bad
	}
	result.transcript, result.reply = strings.TrimSpace(result.transcript), strings.TrimSpace(result.reply)
	if result.transcript == "" && (result.reply != "" || result.delegate) {
		return result, bad
	}
	return result, nil
}
