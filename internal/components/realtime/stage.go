package realtime

import (
	"context"
	"encoding/base64"
	"fmt"
	"github.com/tetetratra/smart-speaker/internal/components/decision"
	"github.com/tetetratra/smart-speaker/internal/components/vadgate"
	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/features/aiusage"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/states/conversationhistory"
	"github.com/tetetratra/smart-speaker/internal/types"
	"log"
	"strconv"
	"time"
)

type Config struct {
	Usage              *aiusage.Store
	Decision           decision.Client
	History            *conversationhistory.Store
	TranscriptionModel string
	WakeMode           *wakemode.Store
	// Display は、会話の音声を受け持つ端末。受け持つ端末の音声だけを Realtime に送る。nil なら全端末の音声を送る。
	Display                               *display.Store
	APIKey, Model, Endpoint, Instructions string
	TurnDetection, NoiseReduction         string
	Generation                            *generation.Store
	// Pause は読み上げの一時停止。話し始めで止め、話し終わりで自動再開を予約する。再開するかどうかは会話の流れが決める。
	Pause       *playbackpause.Store
	RotateAfter time.Duration
	QuietAfter  time.Duration
}

type assistantItem struct {
	responseAuthor  types.ResponseAuthor
	generation      types.GenerationID
	generated, sent string
	playbackReplyID string
	usageOrigin     string
	usageFollowup   bool
	usageSent       bool
}

// stage は Realtime API との1本の会話セッション。セッションの管理（realtime-session）・音声入力（realtime-input）・
// 読み上げ（realtime-response）の3つのコンポーネントが、この接続と状態を共有する。状態を書き換えるのは1本のイベントループだけなので、ロックは要らない。
type stage struct {
	wakeModeRequired, wakeGated bool
	// pendingRequests は、まだ送っていない読み上げ依頼。届いた順にためて1件ずつ送る。
	pendingRequests     []types.ResponseRequest
	awaitingInputCommit string
	itemOrder           []string

	pendingOutput map[string]bool
	// session・input・response は、グラフ上の3つのコンポーネント。
	session, input, response    *graph.Stage
	cfg                         Config
	queue                       *eventqueue.Queue[incoming]
	controller                  *generation.Controller
	transport                   *transport
	dialCancel                  context.CancelFunc
	setupDeadline               time.Time
	connectionNow               func() time.Time // テストで接続時刻を固定する。
	reconnect                   reconnectState
	retryTimer                  *time.Timer
	epoch                       uint64
	connecting, ready, speaking bool
	started                     time.Time
	// lastTalk は最後の会話の時刻。会話の時計（conversationclock）が、会話AIが応答するか頭脳AIへ任せた発話のたびに知らせる（TalkAction）。
	// セッションを張り直すかの判定に使う。
	lastTalk time.Time
	// awake は、前の見回りで半覚醒だったか。半覚醒になったことに気づいたら、会話の時計を進める。
	awake bool
	peers map[string]bool
	// inputPeer は、最後に音声が届いた時点で受け持っていた端末。替わったら、前の端末の未確定の音声を捨てる。
	inputPeer      string
	inputSelection uint64
	vad            audioGate
	vadWaitingPeer string
	// clearing は、送った input_audio_buffer.clear のうち、input_audio_buffer.cleared がまだ届いていない数。
	// 0 より大きい間に届く発話の始まり・終わり・確定は捨てた音声のものなので受け付けない。続けて2回捨てても、2つ目の cleared まで待つ。
	clearing     int
	pendingAudio [][]byte
	items        map[string]*assistantItem
	previous     map[string]string
	repairs      map[string]bool
	voice        *voiceTurn
	// voiceDelivery は、会話の進行がこの発話への返答を読み上げに渡し終えるまで保持する。
	voiceDelivery  string
	voiceDelegated bool
}

// Stages は、1本の会話セッションを共有する3つのコンポーネントと、会話の時計に渡す処理。
type Stages struct {
	// Session は、接続・切断・張り直しと、接続状態・セッション開始の目印を受け持つ。共有のイベントループもここで動かす。
	Session *graph.Stage
	// Input は、音声入力・発話の区切り・会話AIの応答を受け持つ。
	Input *graph.Stage
	// Response は、読み上げの依頼・文章・読み上げ済みの記録を受け持つ。
	Response *graph.Stage
	// Talk は、会話の時計から最後の会話の時刻を受け取る処理。張り直しの判定に使う。
	Talk TalkAction
}

// NewStages は、1本の会話セッションを共有する、セッションの管理（session）・音声入力（input）・読み上げ（response）の
// 3つのコンポーネントを作る。イベントループは session 側が動かし、ほかの2つは受けたイベントをそのループへ渡す。
// どのコンポーネントの出入り口を通るかを分けているだけで、状態は共有している。
func NewStages(cfg Config) (Stages, error) {
	return newStages(cfg, func() (audioGate, error) { return vadgate.New() })
}

type audioGate interface {
	Waiting() bool
	Reset()
	Input([]byte, time.Time, time.Duration) []byte
	Extend(time.Time, time.Duration)
	Expire(time.Time, bool, bool) bool
}

func newStages(cfg Config, newGate func() (audioGate, error)) (Stages, error) {
	if cfg.APIKey == "" {
		return Stages{}, fmt.Errorf("realtime: API key is required")
	}
	if cfg.Model == "" {
		cfg.Model = "gpt-realtime-2.1"
	}
	if cfg.TurnDetection == "" {
		cfg.TurnDetection = "semantic_vad"
	}
	if cfg.TurnDetection != "semantic_vad" && cfg.TurnDetection != "server_vad" {
		return Stages{}, fmt.Errorf("realtime: 発話区切りはsemantic_vadまたはserver_vadを指定してください: %s", cfg.TurnDetection)
	}
	if cfg.NoiseReduction == "" {
		cfg.NoiseReduction = "far_field"
	}
	if cfg.NoiseReduction != "far_field" && cfg.NoiseReduction != "near_field" {
		return Stages{}, fmt.Errorf("realtime: ノイズ除去はfar_fieldまたはnear_fieldを指定してください: %s", cfg.NoiseReduction)
	}
	if cfg.Generation == nil {
		return Stages{}, fmt.Errorf("realtime: 世代のStoreが必要")
	}
	if cfg.Pause == nil {
		return Stages{}, fmt.Errorf("realtime: 一時停止のStoreが必要")
	}
	if cfg.RotateAfter <= 0 {
		cfg.RotateAfter = 55 * time.Minute
	}
	if cfg.QuietAfter <= 0 {
		cfg.QuietAfter = quietFor
	}
	gate, err := newGate()
	if err != nil {
		return Stages{}, fmt.Errorf("ローカルVADの初期化: %w", err)
	}
	s := &stage{cfg: cfg, queue: eventqueue.New[incoming](boundQueuedAudio), controller: generation.NewController(cfg.Generation), peers: map[string]bool{}, vad: gate}
	s.session = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), Run: s.run, CloseFn: func() error { return nil }}
	s.input = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), CloseFn: func() error { return nil }}
	s.input.Run = func(ctx context.Context) { s.forward(ctx, s.input) }
	s.response = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), CloseFn: func() error { return nil }}
	s.response.Run = func(ctx context.Context) { s.forward(ctx, s.response) }
	return Stages{Session: s.session, Input: s.input, Response: s.response, Talk: TalkAction{s: s}}, nil
}

// TalkAction は、会話の時計（conversationclock）から、会話があるたびにすぐ呼ばれる処理。最後の会話の時刻を、イベントループで更新させる。
// 張り直すかどうかは、イベントループの見回り（tick）が決める。
type TalkAction struct{ s *stage }

// talked は、イベントループへ渡す最後の会話の時刻。
type talked time.Time

func (a TalkAction) After() time.Duration    { return 0 }
func (a TalkAction) Run(ctx context.Context) { a.s.queue.Push(incoming{event: talked(time.Now())}) }

// emit は、イベントの種類に応じて、セッションの管理・音声入力・読み上げのどれかの出口から出す。
func (s *stage) emit(ctx context.Context, e types.Event) {
	node := s.response
	switch e := e.(type) {
	case types.EventRealtimeStatus, types.EventVADWaiting:
		node = s.session
	case types.EventGenerationChanged, types.EventSpeechStart, types.EventSpeechEnd, types.EventConversationActive, types.EventVoiceDecision:
		node = s.input
	case types.EventConversationInput:
		switch {
		case e.ConversationInput.Source == types.SessionStartSource:
			node = s.session
		case e.ConversationInput.Role == types.RoleUser:
			node = s.input
		}
	}
	select {
	case <-ctx.Done():
	case node.Downstream <- e:
	}
}

// forward は、音声入力側・読み上げ側が受けたイベントを、共有のイベントループへ渡す。下流の channel はイベントループが閉じる。
func (s *stage) forward(ctx context.Context, node *graph.Stage) {
	for {
		e, ok := node.Receive(ctx)
		if !ok {
			return
		}
		s.queue.Push(incoming{event: e})
	}
}

// status は接続状態を画面へ知らせる。エラーの詳細はログと会話の記録に残す。
func (s *stage) status(ctx context.Context, status, message string) {
	if message != "" {
		log.Printf("Realtime: %s: %s", status, message)
	}
	s.emit(ctx, types.EventRealtimeStatus{RealtimeStatus: types.RealtimeStatus{Status: status}})
}
func (s *stage) run(ctx context.Context) {
	defer close(s.response.Downstream)
	defer close(s.input.Downstream)
	defer close(s.session.Downstream)
	defer s.cancelVoice()
	defer s.cancelDial()
	defer s.stopRetryTimer()
	defer func() {
		if s.transport != nil {
			s.transport.close()
		}
	}()
	go func() {
		for {
			e, ok := s.session.Receive(ctx)
			if !ok {
				return
			}
			s.queue.Push(incoming{event: e})
		}
	}()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.queue.Push(incoming{event: time.Now()})
			}
		}
	}()
	for {
		in, ok := s.queue.Pop(ctx)
		if !ok {
			return
		}
		if in.event != nil {
			switch e := in.event.(type) {
			case decisionDone:
				s.decisionFinished(ctx, e)
				s.maybeRespond(ctx)
			case types.Event:
				s.handle(ctx, e)
			case time.Time:
				s.tick(ctx, e)
			case reconnectDue:
				s.retryDue(ctx, time.Time(e))
			case talked:
				s.lastTalk = time.Time(e)
				if s.vad != nil {
					s.vad.Extend(s.lastTalk, s.vadWindow())
				}
			}
			continue
		}
		if in.epoch != s.epoch {
			if in.conn != nil {
				in.conn.close()
			}
			continue
		}
		if in.err != nil {
			s.apiError(ctx, in.err)
			continue
		}
		if in.conn != nil {
			s.cancelDial()
			s.setupDeadline = s.connectionTime().Add(sessionSetupTimeout)
			s.transport = in.conn
			s.transport.run(ctx, s.queue)
			s.pendingOutput = map[string]bool{}
			s.itemOrder = nil
			s.items = map[string]*assistantItem{}
			s.previous = map[string]string{}
			s.repairs = map[string]bool{}
			s.clearing = 0
			instructions := s.cfg.Instructions
			s.wakeModeRequired = s.wakeRequired()
			s.wakeGated = s.cfg.WakeMode != nil && s.cfg.WakeMode.Snapshot().Gated()
			s.transport.send(sessionUpdate(s.cfg, instructions))
			continue
		}
		s.serverEvent(ctx, in.data)
	}
}

// connect は Realtime API に新しいセッションを張る。前のセッションの会話は復元しない。
// Realtime に持たせるのは今のセッションのやりとりだけで、以前の会話や長期メモリが要る質問は頭脳AIが全履歴を読んで答える。
func (s *stage) connect(ctx context.Context) bool {
	if s.connecting || s.transport != nil {
		return true
	}
	now := s.connectionTime()
	if ctx.Err() != nil || !s.reconnect.canStart(now) {
		return false
	}
	s.stopRetryTimer()
	s.reconnect.started()
	s.connecting = true
	s.setupDeadline = now.Add(sessionSetupTimeout)
	dialCtx, cancel := context.WithCancel(ctx)
	s.dialCancel = cancel

	s.epoch++
	s.status(ctx, "connecting", "")
	epoch := s.epoch
	go func() {
		t, err := dial(dialCtx, s.cfg, epoch)
		if dialCtx.Err() != nil {
			if t != nil {
				t.close()
			}
			return
		}
		s.queue.Push(incoming{epoch: epoch, conn: t, err: err})
	}()
	return true
}

// apiError はAPIの失敗を通常の会話記録で知らせ、接続を切り直す。
func (s *stage) apiError(ctx context.Context, err error) {
	s.reconnect.failed(s.connectionTime())
	s.disconnect(ctx, err)
	s.recordAPIError(ctx, "Realtime API", err)
	if s.reconnect.exhausted {
		log.Printf("Realtime: 再接続を%d回試みましたが失敗しました。サービスを再起動するまで再試行しません", maxReconnectAttempts)
		return
	}
	s.armRetry(ctx)
}

func (s *stage) recordAPIError(ctx context.Context, api string, err error) {
	s.saveRecord(ctx, types.ConversationInput{ID: fmt.Sprintf("%d/api-error/%d", s.epoch, time.Now().UnixNano()), Role: types.RoleSystem,
		Source: types.RealtimeSource, Title: api + "の呼び出しに失敗", CreatedAt: time.Now(), Record: types.ConversationRecord{Text: api + "の呼び出しに失敗しました。"}, Error: err.Error(), ConversationFlags: types.ConversationFlags{RetainTitleOnly: true}})
}

func (s *stage) disconnect(ctx context.Context, err error) {
	s.resetVAD()
	s.cancelVoice()
	s.voiceDelivery = ""
	s.voiceDelegated = false
	s.cancelDial()
	s.setupDeadline = time.Time{}
	s.epoch++ // キューに残る旧接続のイベントを、その場で失効させる。
	if s.transport != nil {
		s.transport.close()
	}
	s.transport = nil

	s.connecting = false
	s.ready = false
	s.speaking = false
	s.awaitingInputCommit = ""
	s.pendingRequests = nil
	s.pendingAudio = nil

	s.repairs = nil
	s.pendingOutput = nil
	s.items = nil
	s.previous = nil
	s.itemOrder = nil
	// 話し終わりや書き起こしが届かなくなるので、止めていた読み上げを再開する。旧応答の音声は、すぐ後で世代を進めて捨てる。
	s.cfg.Pause.Reset()
	s.status(ctx, "error", err.Error())
	s.publishVADWaiting(ctx)

	// 接続をまたいだ旧応答を次の世代へ付け替えない。
	if change, ok := s.controller.Start("disconnect/" + strconv.FormatUint(s.epoch, 10)); ok {
		s.emit(ctx, types.EventGenerationChanged{GenerationChanged: change})
	}
}
func (s *stage) handle(ctx context.Context, e types.Event) {
	switch e := e.(type) {
	case types.EventConversationInput:
		// 記録係から届く記録のうち、参考情報にするものだけを追加する。
		// 判断AIは共有の履歴から本人の文字投稿を読む。
	case types.EventVoiceTurnSettled:
		if e.RecordID == s.voiceDelivery {
			s.voiceDelivery = ""
			s.voiceDelegated = false
			s.maybeRespond(ctx)
		}
	case types.EventResponseRequest:
		if s.transport == nil && !s.connect(ctx) {
			return
		}
		if !s.ready && len(s.pendingRequests) >= maxSetupResponses {
			return
		}
		s.pendingRequests = append(s.pendingRequests, e.ResponseRequest)
		s.maybeRespond(ctx)
	case types.EventRTCPeerOutputSink:
		p := e.RTCPeerOutputSink
		if p.Connected {
			s.peers[p.PeerID] = true
			s.connect(ctx)
		} else {
			delete(s.peers, p.PeerID)
			if len(s.peers) == 0 {
				s.pauseReconnect()
				s.disconnect(ctx, fmt.Errorf("マイク接続が終了しました"))
			}
		}
		if s.vad != nil && s.cfg.Display != nil {
			s.selectInput(ctx)
			s.publishVADWaiting(ctx)
		}
	case types.EventRTCPeerAudioFrame:
		if s.transport == nil && !s.connecting && !s.reconnect.canStart(s.connectionTime()) {
			return
		}
		p := e.RTCPeerAudioFrame
		if s.vad != nil && s.refreshWakeMode(ctx) {
			return
		}
		if s.refreshWakeConversation() {
			return
		}
		if s.cfg.Display != nil {
			// 受け持つ端末が替わったかは、どの端末の音声が届いたときにも確かめる。新しい端末が黙っていても、前の端末の音声を捨てられるように。
			// 前に受け持っていた端末がなければ（起動直後や全端末の切断後）、その後に送った音声はないので捨てない。
			s.selectInput(ctx)
			if p.PeerID != s.inputPeer {
				return
			}
		}
		pcm := normalizePCM16(p.PCM, p.SampleRate, p.Channels)
		if len(pcm) == 0 {
			return
		}
		if s.transport == nil && !s.connect(ctx) {
			return
		}
		pcm = s.gateAudio(ctx, pcm, time.Now())
		if len(pcm) == 0 {
			return
		}
		if !s.ready {
			if !s.canQueueVADAudio(pcm) {
				s.discardInput()
				return
			}
			s.pendingAudio = append(s.pendingAudio, pcm)
			return
		}
		s.transport.send(map[string]any{"type": "input_audio_buffer.append", "audio": base64.StdEncoding.EncodeToString(pcm)})
	case types.EventAudioSent:
		if item := s.items[e.ItemID]; e.End && e.Playback != nil && item != nil && item.playbackReplyID != "" && e.GenerationID == item.generation && s.cfg.Generation.IsCurrent(e.GenerationID) && sameSpokenText(item.generated, item.sent) {
			s.emit(ctx, types.EventPlaybackMarker{PlaybackPoint: *e.Playback, ReplyID: item.playbackReplyID, GenerationID: e.GenerationID})
		}
		s.sent(ctx, e.AudioFrame)
	case types.EventGenerationChanged:
		// 会話の流れが、割り込みと判定して世代を進めた。世代は1ずつ進むので、遮られたのはその1つ前の世代の応答。
		s.recordInterruption(ctx, e.GenerationID-1)
	}
}

// discardInput は、まだ確定していない音声を捨てる。まどろみに入るときと、会話の音声を受け持つ端末が替わったときに呼ぶ。
func (s *stage) discardInput() {
	s.resetVAD()
	s.cancelVoice()
	if s.ready && s.transport != nil {
		s.transport.send(map[string]any{"type": "input_audio_buffer.clear"})
		s.clearing++
	}
	s.pendingAudio = nil
	s.speaking = false
	// 話し終わりや書き起こしが届かなくなるので、止めていた読み上げも再開する。
	s.cfg.Pause.Reset()
	s.awaitingInputCommit = ""
}

func (s *stage) tick(ctx context.Context, now time.Time) {
	if s.connecting && !s.setupDeadline.IsZero() && !now.Before(s.setupDeadline) {
		s.apiError(ctx, fmt.Errorf("Realtimeのセッション設定が時間内に完了しませんでした"))
		return
	}
	s.noticeAwake(ctx)
	if s.refreshWakeMode(ctx) {
		return
	}
	s.refreshWakeConversation()
	if s.vad != nil && s.cfg.Display != nil {
		s.selectInput(ctx)
	}
	if p := s.voice; p != nil && p.committed && !p.done && !p.transcriptReady && now.Sub(p.requestedAt) > 10*time.Second {
		p.done = true
		s.cfg.Pause.Resume()
		s.recordAPIError(ctx, "文字起こし", fmt.Errorf("音声の文字起こしが時間内に返りませんでした"))
	}
	s.expireVAD(ctx, now)
	s.publishVADWaiting(ctx)
	s.maybeRespond(ctx)
	if s.speaking || s.voiceCurrent() && !s.voice.done || len(s.pendingRequests) > 0 || len(s.repairs) > 0 || s.hasPendingOutput() {
		return
	}
	if s.transport == nil {
		if len(s.peers) > 0 && !s.connecting {
			s.connect(ctx)
		}
		return
	}
	if !s.ready {
		return
	}
	if s.shouldRotate(now) {
		s.rotate(ctx)
	}
}

const (
	// rotateAfterQuiet・quietFor：セッションを始めて rotateAfterQuiet 以上たち、quietFor 会話がなければ、張り直す。
	// 会話が一区切りついたところで区切り、Realtime に渡す会話を小さく保つため。区切ったあとに前の話を聞かれたら、頭脳AIが答える。
	rotateAfterQuiet = 30 * time.Minute
	quietFor         = 5 * time.Minute
)

// shouldRotate は、セッションを張り直すかを返す。会話が続いていても、セッションの時間の上限に備えて RotateAfter（既定55分）で張り直す。
func (s *stage) shouldRotate(now time.Time) bool {
	age := now.Sub(s.started)
	return age >= s.cfg.RotateAfter || (age >= rotateAfterQuiet && now.Sub(s.lastTalk) >= quietFor)
}
func (s *stage) rotate(ctx context.Context) {
	s.pauseReconnect()
	s.cancelDial()
	s.setupDeadline = time.Time{}
	s.resetVAD()
	s.cancelVoice()
	s.voiceDelivery = ""
	s.voiceDelegated = false

	s.awaitingInputCommit = ""
	if s.transport != nil {
		s.transport.close()
	}
	s.transport = nil
	s.ready = false
	s.connecting = false
	s.pendingAudio = nil
	s.publishVADWaiting(ctx)
	s.epoch++
	if len(s.peers) > 0 && !s.connect(ctx) {
		s.armRetry(ctx)
	}
}

// recordID は、Realtime の item の ID から、接続をまたいでも重ならない記録の ID を作る。
func (s *stage) recordID(itemID string) string { return fmt.Sprintf("%d/%s", s.epoch, itemID) }

func (s *stage) hasPendingOutput() bool {
	for id := range s.pendingOutput {
		if item := s.items[id]; item != nil && s.cfg.Generation.IsCurrent(item.generation) {
			return true
		}
	}
	return false
}

// saveRecord は、モデルがもう知っている記録を記録係へ渡す。
func (s *stage) saveRecord(ctx context.Context, input types.ConversationInput) {
	input.ModelAlreadyKnows = true
	s.emit(ctx, types.EventConversationInput{ConversationInput: input})
}
