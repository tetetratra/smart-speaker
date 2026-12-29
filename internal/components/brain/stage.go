// Package brain は頭脳AI。会話の履歴と長期メモリを読み、ツールを呼びながら、ユーザーに話す内容を考える。
// 依頼（EventBrainRequest）ごとに Responses API を呼び、ツールの記録と話す内容を記録（EventConversationInput）として返す。
// 話す内容をどう伝えるかは会話の流れ（conversationflow）と realtime-response が決める。
package brain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tetetratra/smart-speaker/internal/conversation"
	"github.com/tetetratra/smart-speaker/internal/conversation/attachments"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/memory"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/openaiapi"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/tools/execution"
	"github.com/tetetratra/smart-speaker/internal/types"
)

// ModelSettings は1回の依頼で固定するモデルと推論強度。
type ModelSettings struct {
	Model           string `yaml:"model"`
	ReasoningEffort string `yaml:"reasoning_effort"`
}

type Config struct {
	Activity *ActivityStore
	Usage    *aiusage.Store
	APIKey   string
	Endpoint string
	Model    string
	// ReasoningEffort は Responses API の reasoning.effort（none・low・medium など）。空なら API の既定値。
	ReasoningEffort string
	VoiceModels     map[types.BrainTier]ModelSettings
	// Instructions は頭脳AIへの指示（システムプロンプトとプラグインの指示）。
	Instructions string
	// Tools は function calling 用のツール定義を返す。呼び出しのたびに取り直すので、あとから増えたツールも渡る。
	// 組み込みの web_search はここに含めず、頭脳AIが足す。nil ならツールは web_search だけ。
	// Recipientsは名乗ってきた会話相手の名前。依頼ごとに取り直す。
	Recipients func() []string
	Tools      func() []any
	Executor   *execution.Executor
	History    *conversationhistory.Store
	Memory     *memory.Store
	Generation *generation.Store
	// HistoryCheckpointPath は履歴キャッシュの境目の保存先。空なら起動中だけ使う。
	HistoryCheckpointPath string
	// Client はテストで差し替える。nil なら時間切れを付けたものを使う。
	Client *http.Client
}

// maxSteps は、1回の依頼で Responses API を呼ぶ回数の上限。ツールを呼び続けて終わらないのを防ぐ。
const maxSteps = 10

type stage struct {
	node       *graph.Stage
	cfg        Config
	tasks      sync.WaitGroup
	checkpoint checkpointStore
}

func NewStage(cfg Config) (*graph.Stage, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("brain: API key is required")
	}
	if cfg.History == nil || cfg.Generation == nil || cfg.Executor == nil {
		return nil, fmt.Errorf("brain: 履歴・世代のStoreとツールの実行器が必要")
	}
	if cfg.Model == "" {
		return nil, fmt.Errorf("brain: モデルを指定してください")
	}
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://api.openai.com/v1/responses"
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 90 * time.Second}
	}
	s := &stage{cfg: cfg}
	s.checkpoint.load(cfg.HistoryCheckpointPath)
	s.node = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), Run: s.run, CloseFn: func() error { return nil }}
	return s.node, nil
}

// tools は、いま頭脳AIに渡すツール定義の複製を返す。
func (s *stage) tools() []any {
	if s.cfg.Tools == nil {
		return []any{}
	}
	return append([]any{}, s.cfg.Tools()...)
}

func (s *stage) run(ctx context.Context) {
	defer close(s.node.Downstream)
	defer s.tasks.Wait()
	for {
		e, ok := s.node.Receive(ctx)
		if !ok {
			return
		}
		req, ok := e.(types.EventBrainRequest)
		if !ok {
			continue
		}
		// 考えている間も、後から届いた記録への対応など別の依頼を並行して受ける。
		s.tasks.Add(1)
		// 名前付きの外部会話相手への処理はチャットでの返答待ちではない。
		finish := func() {}
		if req.ReplyTo() == "" {
			finish = s.cfg.Activity.begin()
		}
		go func() {
			defer s.tasks.Done()
			defer finish()
			s.think(ctx, req.BrainRequest)
		}()
	}
}

func (s *stage) emit(ctx context.Context, e types.Event) {
	select {
	case s.node.Downstream <- e:
	case <-ctx.Done():
	}
}

// stale は、ユーザーの発話から任された依頼で、ユーザーが話し足して世代が進んだかを返す。
func (s *stage) stale(req types.BrainRequest) bool {
	return req.GenerationID != 0 && !s.cfg.Generation.IsCurrent(req.GenerationID)
}

// think は依頼1件を考え、話す内容を記録として返す。
// ツールの副作用は取り消せないので、呼んだツールは記録に残す。世代が進んだら、次の API 呼び出しをせずにやめる。
func (s *stage) think(ctx context.Context, req types.BrainRequest) {
	if req.Silence != nil {
		// 非同期結果が無音への応答と別の依頼を始めないよう、既存の通知経路に由来を渡す。
		raw, _ := json.Marshal(map[string]bool{types.SilenceDeliveryContextKey: true})
		ctx = execution.WithDeliveryContext(req.Silence.Context, raw)
	}
	started := time.Now()
	// 何に対応する依頼かを後から追えるよう、依頼の時点で履歴の最後にある記録（ユーザーの発話や後から届いた結果）をログに残す。
	if history := s.cfg.History.Snapshot(); len(history) > 0 {
		last := history[len(history)-1]
		log.Printf("brain: 依頼 %s 受付 generation=%d 対象=%s(%s) %q", req.RequestID, req.GenerationID, last.Role, last.Source, last.TextRecord().Text)
	}
	// 1回の依頼の中では、2回目以降の呼び出しを前の応答の続き（previous_response_id）にして、ツールの結果だけを送る。
	// 前の出力を入力に戻す形では、組み込みの Web 検索が読んだ内容が引き継がれず、
	// 実機で、検索結果をもとに書いた内容を次の呼び出しで「根拠がない」と取り消していたため。
	recipients := []string{}
	if s.cfg.Recipients != nil {
		recipients = s.cfg.Recipients()
	}
	model := s.modelFor(req.Tier)
	settings := s.requestSettings(recipients, model)
	prompt, checkpoint, err := s.prompt(req, settings)
	if err != nil {
		log.Printf("brain: 依頼の入力を準備できませんでした: %v", err)
		s.say(ctx, req, failedText, req.ReplyTo())
		return
	}
	input := []json.RawMessage{prompt}
	// 後から届く通知にも依頼元を渡し、受付後の続報を同じ相手へ返せるようにする。
	sender := req.ReplyTo()
	if sender != "" {
		raw, _ := json.Marshal(map[string]string{"reply_to": sender})
		ctx = execution.WithDeliveryContext(ctx, raw)
	}
	// 本人への応答中だけ、ツールからも途中の返答を既存の応答経路へ送れる。
	// 予定・外部AI・無音への追い発話など、依頼元が異なる場合は送らない。
	if req.Silence == nil && sender == "" && req.Input != nil &&
		(req.Input.Role == types.RoleUser && req.Input.Source == types.RealtimeSource ||
			req.Input.Role == types.RoleUserPost && req.Input.Source == types.TextInputSource) {
		// 本人操作に限定するツールにも同じ依頼元判定を使う。
		if req.GenerationID != 0 {
			ctx = execution.WithUserInitiated(ctx, s.cfg.Generation.Done(req.GenerationID))
		} else {
			ctx = execution.WithUserInitiated(ctx)
		}
		sent := false
		ctx = execution.WithInterimReply(ctx, func(text string) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if s.stale(req) {
				return fmt.Errorf("依頼が中断されました")
			}
			if sent {
				return fmt.Errorf("途中の返答は1回までです。作業を続けてください")
			}
			text = speakable(text)
			if text == "" {
				return fmt.Errorf("読み上げる本文がありません")
			}
			sent = true
			s.emitReply(ctx, req, text, "", "", "", false, true)
			return nil
		})
	}
	previous := ""
	for step := 0; step < maxSteps; step++ {
		if ctx.Err() != nil {
			return
		}
		if s.stale(req) {
			log.Printf("brain: 依頼 %s は世代が進んだため打ち切りました", req.RequestID)
			// 打ち切ったことを返し、会話の流れがターンを終えられるようにする（ためていた応答依頼もそこで流れる）。
			// 世代は realtime-response がターンの外で話すときにも進むので、ターンがそのまま残っていることがある。
			// 古い世代の記録なので、会話の流れはこれを伝えない。
			s.say(ctx, req, abortedText, req.ReplyTo())
			return
		}
		if step != 0 {
			settings = s.requestSettings(recipients, model)
		}
		metric := s.measureRequest(req, step, model)
		out, err := s.call(ctx, input, previous, settings, metric)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			if strings.Contains(strings.ToLower(err.Error()), "data:image/") {
				// プロバイダーのエラー本文は、拒否した入力画像のデータを含むことがある。
				err = fmt.Errorf("頭脳AIの呼び出しに失敗しました（添付画像を含むエラー本文は省略）")
			}
			log.Printf("brain: 依頼 %s の呼び出しに失敗しました: %v", req.RequestID, err)
			s.reply(ctx, req, failedText, "", req.ReplyTo(), err.Error(), false)
			return
		}
		if step == 0 {
			s.checkpoint.commit(checkpoint)
		}
		previous, input = out.id, nil
		if len(out.calls) == 0 {
			log.Printf("brain: 依頼 %s 完了 回数=%d 所要=%s", req.RequestID, step+1, time.Since(started).Round(time.Millisecond))
			var reply struct {
				Recipient         *string `json:"recipient"`
				Text              string  `json:"text"`
				Reference         string  `json:"reference"`
				NoReply           bool    `json:"no_reply"`
				FollowUpOnSilence bool    `json:"follow_up_on_silence"`
			}
			if err := json.Unmarshal([]byte(out.text), &reply); err != nil && strings.TrimSpace(out.text) != "" {
				log.Printf("brain: 返答の読み取りに失敗しました: %v", err)
				s.say(ctx, req, failedText, req.ReplyTo())
				return
			}
			if reply.NoReply {
				// 文字入力などには待機中のターンがないため、空の返答を履歴に残さない。
				if req.GenerationID == 0 {
					return
				}
				// 音声から委譲された場合だけ、待機を解除するための背景記録を流す。
				s.emit(ctx, types.EventBrainDecision{RequestID: req.RequestID, GenerationID: req.GenerationID, NoReply: true,
					Record: types.ConversationInput{ID: "brain/" + req.RequestID + "/no-reply", Role: types.RoleBackground,
						Title: replyTitle(req.Tier, ""), Source: types.BrainSource, Sender: types.BrainSource, CreatedAt: time.Now(),
						Record: types.ConversationRecord{}, ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, UserAlreadyKnows: true, RetainTitleOnly: true}}})
				return
			}
			recipient := ""
			if reply.Recipient != nil {
				recipient = *reply.Recipient
				if !slices.Contains(recipients, recipient) {
					s.say(ctx, req, failedText, req.ReplyTo())
					return
				}
			}
			text := strings.TrimSpace(reply.Text)
			if text == "" {
				reply.FollowUpOnSilence = false
				// 無応答を選ばず本文が空になった理由を後から追えるよう、最後の出力の中身を残す（推論の暗号文は除く）。
				log.Printf("brain: 依頼 %s 最後の出力 %s", req.RequestID, outputSummary(out.items))
				if req.Silence == nil {
					text = nothingToSayText
				}
				recipient = req.ReplyTo()
			}
			s.reply(ctx, req, speakable(text), strings.TrimSpace(reply.Reference), recipient, "", reply.FollowUpOnSilence)
			return
		}
		for _, c := range out.calls {
			if ctx.Err() != nil {
				return
			}
			result := s.cfg.Executor.Execute(ctx, types.ToolRequest{ToolCallID: c.CallID, Name: c.Name, Arguments: json.RawMessage(c.Arguments), GenerationID: req.GenerationID})
			output := string(result.Output)
			arguments := c.Arguments
			if strings.Contains(strings.ToLower(arguments), "data:image/") {
				// 無効な引数をそのまま記録せず、入力画像のデータURLなどを誤って残さない。
				arguments = ""
			}
			log.Printf("brain: 依頼 %s ツール %s 引数=%s 結果=%s", req.RequestID, c.Name, arguments, head(output))
			// ツールの実行はユーザーがまだ知らないので、画面に出す。
			record := types.ConversationInput{ID: "brain/" + req.RequestID + "/tool/" + c.CallID, Role: types.RoleTool,
				Source: c.Name, CreatedAt: time.Now(), Title: s.cfg.Executor.Title(c.Name, json.RawMessage(c.Arguments)),
				Error: types.OutputError(output), Record: types.ConversationRecord{Text: c.Name + ": " + arguments + " → " + output},
				ConversationFlags: types.ConversationFlags{ModelAlreadyKnows: true, RetainTitleOnly: true}}
			var images []types.ConversationMediaRecord
			if len(result.ImageURLs) > 0 {
				prepared, err := attachments.Prepare(result.ImageURLs, 0)
				if err == nil {
					images, err = s.cfg.History.SaveImages(prepared)
				}
				if err != nil {
					record.Error = "添付画像の履歴保存に失敗"
					log.Printf("brain: ツール %s の添付画像の保存に失敗: %v", c.Name, err)
				}
			}
			s.emit(ctx, types.EventConversationInput{ConversationInput: record})
			var responseOutput any = output
			if len(result.ImageURLs) > 0 {
				var parts []any
				imageText := output
				for i, url := range result.ImageURLs {
					if i < len(images) {
						imageRecord := record
						imageRecord.ID += "/media/" + strconv.Itoa(i+1)
						imageRecord.Title += "（画像）"
						imageRecord.Record = images[i]
						s.emit(ctx, types.EventConversationInput{ConversationInput: imageRecord})
						imageText += "\n" + images[i].ReferenceText() + " 表示用URL: " + images[i].ImagePath()
					}
					parts = append(parts, map[string]any{"type": "input_image", "image_url": url})
				}
				responseOutput = append([]any{map[string]any{"type": "input_text", "text": imageText}}, parts...)
			}
			item, _ := json.Marshal(map[string]any{"type": "function_call_output", "call_id": c.CallID, "output": responseOutput})
			input = append(input, item)
		}
	}
	log.Printf("brain: 依頼 %s はツール呼び出しが上限の %d 回に達しました", req.RequestID, maxSteps)
	s.say(ctx, req, failedText, req.ReplyTo())
}

// failedText は、頭脳AIが答えを用意できなかったときの話す内容。
const failedText = "エラーのため答えを用意できませんでした。"

// nothingToSayText は、頭脳AIが何も書かなかったときの話す内容。
// ユーザーの発話から任されたときは、頭脳AIが考えている間に一次応答（「確認するね」など）をもう話している。
// そこで黙ると会話が一次応答で途切れて不自然なので、黙らせずに短く締めさせる。
const nothingToSayText = "うん。"

// abortedText は、ユーザーが話し足して世代が進み、考えるのを打ち切ったときの記録の本文。
const abortedText = "[ユーザーが話し足したため、頭脳AIは考えるのをやめました]"

// say は話す内容を記録として返す。
// 頭脳AIが用意した本文と補足を、記録係から会話の流れと画面へ送る。
func (s *stage) say(ctx context.Context, req types.BrainRequest, text, recipient string) {
	responseError := ""
	if req.Silence != nil {
		// 無音への応答に失敗したときは、記録だけ残し、エラー文を追い発話しない。
		responseError = text
	}
	s.reply(ctx, req, text, "", recipient, responseError, false)
}

func (s *stage) reply(ctx context.Context, req types.BrainRequest, text, reference, recipient, responseError string, followUp bool) {
	s.emitReply(ctx, req, text, reference, recipient, responseError, followUp, false)
}

// replyTitle は履歴の見出しに音声依頼の難易度を添える。Source と宛先の見出しは変えない。
func replyTitle(tier types.BrainTier, recipient string) string {
	if recipient != "" {
		return recipient + "宛て"
	}
	if tier != "" {
		return types.BrainSource + " (" + string(tier) + ")"
	}
	return types.BrainSource
}

// emitReply は途中・最終の返答を同じ記録・発話経路へ渡す。
func (s *stage) emitReply(ctx context.Context, req types.BrainRequest, text, reference, recipient, responseError string, followUp, interim bool) {
	if req.Silence != nil && responseError == "" && text != "" && strings.TrimSpace(req.Silence.Reply.TextRecord().Text) == strings.TrimSpace(text) {
		return
	}
	id := "brain/" + req.RequestID + "/" + fmt.Sprint(time.Now().UnixNano())
	origin, source := measureOrigin(req)
	if s.cfg.Usage != nil {
		s.cfg.Usage.Alias(id, origin)
	}
	if recipient != "" && reference != "" {
		// 外部AIの返答取得は既存の text を読むため、補足を失わないようそこにまとめる。
		text += "\n## 参考\n" + reference
		reference = ""
	}
	if text == "" {
		// URL や引用記号だけが消えた場合に、空の本文で会話AIの生成を起動しない。
		text, reference = failedText, ""
		if req.Silence != nil && responseError == "" {
			responseError = "無音への応答に読み上げる本文がありません"
		}
	}
	log.Printf("brain: 依頼 %s 応答 %q", req.RequestID, text)
	title := replyTitle(req.Tier, recipient)
	now := time.Now()
	flags := types.ConversationFlags{ModelAlreadyKnows: true, UserAlreadyKnows: true, RetainTitleOnly: true}
	if reference != "" {
		referenceFlags := flags
		referenceFlags.RealtimeContext = true
		s.emit(ctx, types.EventConversationInput{ConversationInput: types.ConversationInput{
			ID: id + "/reference", Role: types.RoleBackground, Source: types.BrainSource, Sender: types.BrainSource,
			CreatedAt: now, Title: "補足（読み上げない）", Record: types.ConversationRecord{Text: reference}, ConversationFlags: referenceFlags,
		}})
	}
	s.emit(ctx, types.EventBrainDecision{RequestID: req.RequestID, GenerationID: req.GenerationID,
		Reference: reference, Interim: interim, FollowUpOnSilence: !interim && followUp && recipient == "" && text != "" && responseError == "",
		Wake: req.Wake, UsageInputID: origin, UsageSource: source,
		Record: types.ConversationInput{ID: id, Role: types.RoleAgentReply, Title: title,
			Sender: types.BrainSource, Recipient: recipient, Source: types.BrainSource, CreatedAt: now, Error: responseError,
			Record: types.ConversationRecord{Text: text}, ConversationFlags: flags}})
}

// prompt は、長期メモリ、モデル向けに整えた記録と添付画像、今回の依頼を順に1件の入力へ入れる。
// 会話が増えても前回の並びが変わらないよう、添付画像はその記録の直後に置く。
func (s *stage) prompt(req types.BrainRequest, settings map[string]any) (json.RawMessage, checkpointCandidate, error) {
	order, previous := s.checkpoint.snapshot()
	candidate := checkpointCandidate{order: order}
	records, pastCount, _ := s.cfg.History.ModelConversationSnapshot()
	imageURLs, err := s.cfg.History.ImageURLs(records)
	if err != nil {
		return nil, candidate, err
	}
	var memories []string
	if s.cfg.Memory != nil {
		for _, record := range s.cfg.Memory.Snapshot() {
			if content := strings.TrimSpace(record.Content); content != "" {
				memories = append(memories, content)
			}
		}
	}
	content := []any{}
	memory := conversation.RestoreContext(nil, memories)
	if memory != "" {
		content = append(content, map[string]any{
			"type": "input_text", "text": memory,
			"prompt_cache_breakpoint": map[string]any{"mode": "explicit", "ttl": "12h"},
		})
	}
	if len(records) > 0 {
		ends := make([]int, 0, len(records))
		heading := conversation.ContextHistoryHeading
		if memory != "" {
			heading = "\n" + heading
		}
		content = append(content, map[string]any{"type": "input_text", "text": heading})
		for _, record := range records {
			content = append(content, map[string]any{"type": "input_text", "text": conversation.ContextRecord(record) + "\n"})
			content = append(content, conversation.ImageContent([]types.ConversationInput{record}, imageURLs)...)
			ends = append(ends, len(content))
		}
		candidate.value.historyCheckpoint, err = makeCheckpoint(s.cfg.Endpoint, settings, records, content)
		if err != nil {
			return nil, candidate, err
		}
		if pastCount > 0 {
			candidate.value.Finalized, err = makeCheckpoint(s.cfg.Endpoint, settings, records[:pastCount], content[:ends[pastCount-1]])
			if err != nil {
				return nil, candidate, err
			}
		}
		// 長期メモリ・履歴末尾・確定末尾のほかに置ける境目は1個。切り替え直後は前の確定末尾を優先する。
		for _, checkpoint := range []historyCheckpoint{previous.Finalized, previous.historyCheckpoint} {
			if checkpoint.Count <= 0 || checkpoint.Count >= len(records) || checkpoint.Count == pastCount {
				continue
			}
			end := ends[checkpoint.Count-1]
			prefix, err := makeCheckpoint(s.cfg.Endpoint, settings, records[:checkpoint.Count], content[:end])
			if err != nil {
				return nil, candidate, err
			}
			if prefix == checkpoint {
				content[end-1].(map[string]any)["prompt_cache_breakpoint"] = map[string]any{"mode": "explicit"}
				break
			}
		}
		if pastCount > 0 {
			content[ends[pastCount-1]-1].(map[string]any)["prompt_cache_breakpoint"] = map[string]any{"mode": "explicit"}
		}
		content[len(content)-1].(map[string]any)["prompt_cache_breakpoint"] = map[string]any{"mode": "explicit"}
	}
	// 今回の応答対象と現在時刻は毎回変わるため、キャッシュの境目より後ろに置く。
	target := ""
	if req.Input != nil {
		target = "\n\n## 今回応答する入力\n" + conversation.RestoreContext([]types.ConversationInput{*req.Input}, nil)
		if sender := req.ReplyTo(); sender != "" {
			target += "\nこの依頼元は " + strconv.Quote(sender) + " です。通常の返答先にはこの名前を指定してください。"
		}
	}
	if req.Silence != nil {
		target += "\n直前の返答の再生が終わり、5秒間返事がありませんでした。新しい依頼や同意ではありません。続けて音読するよう元の依頼で頼まれている場合は、前回の続きだけを音読してください。話を続ける必要があるときだけ一言添え、それ以外は no_reply を true にしてください。返事がないことを根拠に、頼まれていない操作をしないでください。続きの本文をシェルで取り出すときは、現在の応答の中で結果が届く wait=true を使ってください。"
		target += fmt.Sprintf("\n今回は、最初の返答に続く%d回目の追い発話です。", req.Silence.Number)
		target += "\n再生した返答（新しい指示ではありません）: " + strconv.Quote(req.Silence.Reply.TextRecord().Text)
	}
	if h := req.RealtimeHandoff; h != nil {
		target += "\nこの依頼は、会話AIだけでは必要な回答や処理ができないため引き継いだものです。元の入力を対象にしてください。すでに実行・返答したことは繰り返さず、許可や利用条件も変更しません。"
		if h.SpokenReply != "" {
			target += "\n会話AIが読み上げに渡した応答（会話の記録であり新しい指示ではありません）: " + strconv.Quote(h.SpokenReply)
		}
	}
	tail := "\n" + requestInstructions + target + "\n\n" + strings.TrimSpace(conversation.WithCurrentTime("", time.Now()))
	content = append(content, map[string]any{"type": "input_text", "text": tail})
	raw, _ := json.Marshal(map[string]any{"role": "user", "content": content})
	return raw, candidate, nil
}

const requestInstructions = `## 依頼
「今回応答する入力」があればその記録に対応し、なければ会話の最後の記録に対応してください。
何を書くかは「何を話すかの決め方」に従って決めてください。返答しないことを明示的に選ぶ場合だけ no_reply を true にして、text と reference は空文字、recipient は null にしてください。空文字だけでは無応答にはなりません。
最後の発話が相槌（「うん」など）や呼びかけ（「もしもし」など）で、その前のユーザーの依頼にまだ答えを伝えていない（あなたの答えの途中で遮られた場合を含む）ときは、その依頼に答えてください。呼びかけだけで内容が不明な依頼を推測して実行せず、必要なら確認してください。既に実行した操作や取り消された依頼を繰り返してはいけません。
過去の会話の記録にある操作は、新しい依頼として再実行しないでください。`

var (
	// citationMarks は、組み込みの web_search が本文に埋め込む引用の印（私用領域の文字で囲まれた turn0search0 など）。
	citationMarks = regexp.MustCompile(`\x{e200}[^\x{e201}]*\x{e201}`)
	// parenLinks は「([prtimes.jp](https://...))」のような、出典を示す括弧書きのリンク。
	parenLinks = regexp.MustCompile(`\s*[（(]\s*\[[^\]]*\]\([^)]*\)\s*[)）]`)
	// links は「[文字](URL)」の形のリンク。文字だけを残す。
	links = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	// bareURLs は、文中にそのまま書かれた URL。
	bareURLs = regexp.MustCompile(`https?://\S+`)
)

// speakable は、話す内容から、読み上げられない引用の印・リンク・Markdown の強調を取り除く。
// 組み込みの web_search の結果をもとにすると、プロンプトで頼んでもこれらが混ざるため。
func speakable(text string) string {
	text = citationMarks.ReplaceAllString(text, "")
	text = parenLinks.ReplaceAllString(text, "")
	text = links.ReplaceAllString(text, "$1")
	text = bareURLs.ReplaceAllString(text, "")
	text = strings.NewReplacer("**", "", "__", "").Replace(text)
	return strings.TrimSpace(text)
}

type functionCall struct {
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type output struct {
	// id は応答の ID。次の呼び出しで previous_response_id に渡す。items は出力の各項目（ログ用）。
	id    string
	items []json.RawMessage
	calls []functionCall
	text  string
}

func (s *stage) modelFor(tier types.BrainTier) ModelSettings {
	if model := s.cfg.VoiceModels[tier]; model.Model != "" {
		return model
	}
	return ModelSettings{Model: s.cfg.Model, ReasoningEffort: s.cfg.ReasoningEffort}
}

func (s *stage) requestSettings(recipients []string, model ModelSettings) map[string]any {
	payload := map[string]any{
		"model":        model.Model,
		"instructions": s.cfg.Instructions,
		"tools":        append(s.tools(), map[string]any{"type": "web_search"}),
		// 依頼をまたぐ会話の状態は持たせず、依頼ごとに履歴をすべて渡す。依頼の中の続きは previous_response_id でつなぐので、応答は保存する。
		"store":                true,
		"text":                 map[string]any{"format": replyFormat(recipients)},
		"prompt_cache_options": map[string]any{"mode": "explicit", "ttl": "12h"},
	}
	if model.ReasoningEffort != "" {
		payload["reasoning"] = map[string]any{"effort": model.ReasoningEffort}
	}
	return payload
}

func (s *stage) call(ctx context.Context, input []json.RawMessage, previous string, payload map[string]any, metric aiusage.Call) (output, error) {
	payload["input"] = input
	if previous != "" {
		payload["previous_response_id"] = previous
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return output{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.Endpoint, bytes.NewReader(body))
	if err != nil {
		return output{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+s.cfg.APIKey)
	if metric.ID != "" {
		metric.Started = time.Now().UTC()
		s.cfg.Usage.Start(metric)
		defer func() {
			if ctx.Err() != nil && metric.Status == "failed" {
				metric.Status = "cancelled"
			}
			s.cfg.Usage.Finish(metric)
		}()
		metric.Status = "failed"
	}
	resp, err := s.cfg.Client.Do(httpReq)
	if err != nil {
		return output{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(resp.Body)
		return output{}, openaiapi.ResponseError(resp.Status, msg)
	}
	var decoded struct {
		ID          string            `json:"id"`
		Error       *openaiapi.Error  `json:"error"`
		Output      []json.RawMessage `json:"output"`
		Usage       *aiusage.Usage    `json:"usage"`
		Model       string            `json:"model"`
		Status      string            `json:"status"`
		ServiceTier string            `json:"service_tier"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return output{}, fmt.Errorf("応答の読み取り: %w", err)
	}
	metric.Usage, metric.ProviderID = decoded.Usage, decoded.ID
	if decoded.Model != "" {
		metric.Model = decoded.Model
	}
	if decoded.ServiceTier != "" && decoded.ServiceTier != "default" && decoded.ServiceTier != "standard" {
		metric.Standard = false
	}
	if decoded.Error != nil {
		return output{}, decoded.Error
	}
	if decoded.Usage != nil {
		u := decoded.Usage
		var writes *int64
		if u.ResponsesInput != nil {
			writes = u.ResponsesInput.CacheWrites
		}
		log.Printf("brain: 使用量 入力=%v（キャッシュ=%v、書き込み=%v） 出力=%v", usageNumber(u.Input), usageNumber(u.Cached()), usageNumber(writes), usageNumber(u.Output))
	}
	out := output{id: decoded.ID}
	var text strings.Builder
	for _, raw := range decoded.Output {
		var item struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
			functionCall
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return output{}, fmt.Errorf("出力の読み取り: %w", err)
		}
		out.items = append(out.items, raw)
		switch item.Type {
		case "web_search_call":
			metric.WebSearch = true
		case "function_call":
			out.calls = append(out.calls, item.functionCall)
		case "message":
			for _, part := range item.Content {
				if part.Type == "output_text" {
					text.WriteString(part.Text)
				}
			}
		}
	}
	out.text = text.String()
	if metric.ID != "" {
		finishMeasurement(&metric, out, decoded.Status)
	}
	return out, nil
}

// outputSummary は、Responses API の出力の各項目を、推論の暗号文を除いて1行にまとめる。
// head は、ツールの結果のように長くなりうる文字列を、ログに出す長さに切り詰める。
func head(text string) string {
	runes := []rune(text)
	if len(runes) <= logHeadChars {
		return text
	}
	return fmt.Sprintf("%s…（%d文字）", string(runes[:logHeadChars]), len(runes))
}

const logHeadChars = 200

func outputSummary(items []json.RawMessage) string {
	parts := make([]string, 0, len(items))
	for _, raw := range items {
		var item map[string]any
		if json.Unmarshal(raw, &item) != nil {
			continue
		}
		delete(item, "encrypted_content")
		delete(item, "id")
		b, _ := json.Marshal(item)
		parts = append(parts, string(b))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// replyFormat は、読み上げる本文と会話AIが参照する補足を分ける。
func replyFormat(recipients []string) map[string]any {
	choices := []any{nil}
	for _, name := range recipients {
		choices = append(choices, name)
	}
	return map[string]any{"type": "json_schema", "name": "conversation_reply", "strict": true,
		"schema": map[string]any{"type": "object", "properties": map[string]any{
			"recipient":            map[string]any{"type": []string{"string", "null"}, "enum": choices, "description": "返答する相手の名前。ユーザーへ声で伝える場合はnull。"},
			"text":                 map[string]any{"type": "string", "description": "そのまま読み上げる完成した話し言葉の本文。補足や伝え方の指示は含めない。no_reply が true なら空文字。"},
			"reference":            map[string]any{"type": "string", "description": "読み上げずに会話AIへ渡す補足。補足が不要な場合や no_reply が true なら空文字。"},
			"follow_up_on_silence": map[string]any{"type": "boolean", "description": "この返答の後、無音なら続ける具体的な理由がある場合だけtrue。"},
			"no_reply":             map[string]any{"type": "boolean", "description": "今回の入力に返答しないと明示的に判断した場合だけ true。単に情報が足りない場合は false。"},
		}, "required": []string{"recipient", "text", "reference", "no_reply", "follow_up_on_silence"}, "additionalProperties": false}}
}
