package realtime

import (
	"context"
	"encoding/base64"
	"fmt"
	"github.com/tetetratra/smart-speaker/internal/eventqueue"
	"github.com/tetetratra/smart-speaker/internal/features/display"
	"github.com/tetetratra/smart-speaker/internal/features/generation"
	"github.com/tetetratra/smart-speaker/internal/features/playbackpause"
	"github.com/tetetratra/smart-speaker/internal/features/wakemode"
	"github.com/tetetratra/smart-speaker/internal/graph"
	"github.com/tetetratra/smart-speaker/internal/types"
	"log"
	"strconv"
	"time"
)

type Config struct {
	WakeMode *wakemode.Store
	// Display は、会話の音声を受け持つ端末。受け持つ端末の音声だけを Realtime に送る。nil なら全端末の音声を送る。
	Display                               *display.Store
	APIKey, Model, Endpoint, Instructions string
	TurnDetection, NoiseReduction         string
	Generation                            *generation.Store
	// Pause は読み上げの一時停止。話し始めで止め、話し終わりで自動再開を予約する。再開するかどうかは会話の流れが決める。
	Pause       *playbackpause.Store
	RotateAfter time.Duration
}

type response struct {
	generation types.GenerationID
	items      map[string]bool
	// commentary は、まだ読み上げていない前置きの item。final は、最終回答の item が来たか。
	commentary []*commentaryItem
	final      bool
}

// commentaryItem は、読み上げるか決まるまで取っておく前置きの item と、その文章。
type commentaryItem struct {
	id, text string
}

func (r *response) commentaryItem(id string) *commentaryItem {
	for _, c := range r.commentary {
		if c.id == id {
			return c
		}
	}
	return nil
}

type assistantItem struct {
	generation      types.GenerationID
	generated, sent string
	playbackReplyID string
}

// stage は Realtime API との1本の会話セッション。セッションの管理（realtime-session）・文字起こし（realtime-transcription）・
// 応答生成（realtime-response）の3つのコンポーネントが、この接続と状態を共有する。状態を書き換えるのは1本のイベントループだけなので、ロックは要らない。
type stage struct {
	wakeModeRequired, wakeGated bool
	// pendingRequests は、まだ送っていない応答依頼。生成中の応答があると次の response.create を送れないので、届いた順にためて1件ずつ送る。
	pendingRequests     []types.ResponseRequest
	awaitingInputCommit string
	itemOrder           []string
	externalPending     map[string]bool
	externalApplied     map[string]bool
	externalRequested   map[string]bool
	externalRecords     map[string]types.ConversationRecord
	externalOrder       []string
	pendingOutput       map[string]bool
	// lastSpoken は、今のセッションで最後に端末へ送り終えた読み上げの一区切り。
	lastSpoken types.ConversationRecord
	// session・transcription・response は、グラフ上の3つのコンポーネント。
	session, transcription, response *graph.Stage
	cfg                              Config
	queue                            *eventqueue.Queue[incoming]
	controller                       *generation.Controller
	transport                        *transport
	epoch                            uint64
	connecting, ready, speaking      bool
	active                           string
	started                          time.Time
	// lastTalk は最後の会話の時刻。会話の時計（conversationclock）が、振り分けが相手にすると判定した発話のたびに知らせる（TalkAction）。
	// セッションを張り直すかの判定に使う。
	lastTalk time.Time
	// awake は、前の見回りで半覚醒だったか。半覚醒になったことに気づいたら、会話の時計を進める。
	awake bool
	peers map[string]bool
	// inputPeer は、最後に音声が届いた時点で受け持っていた端末。替わったら、前の端末の未確定の音声を捨てる。
	inputPeer string
	// clearing は、送った input_audio_buffer.clear のうち、input_audio_buffer.cleared がまだ届いていない数。
	// 0 より大きい間に届く発話の始まり・終わり・確定は捨てた音声のものなので受け付けない。続けて2回捨てても、2つ目の cleared まで待つ。
	clearing     int
	pendingAudio [][]byte
	responses    map[string]*response
	items        map[string]*assistantItem
	previous     map[string]string
	repairs      map[string]bool
	// commentary は、前置き（phase が commentary）の item。読み上げに流さない。
	commentary      map[string]bool
	userGenerations map[string]types.GenerationID
	// pausedSpeech は、話し始めでアシスタントの発話を途中で一時停止したユーザーの発話の item。
	pausedSpeech map[string]bool
	// candidatesInFlight は、頼んだがまだできあがっていない候補。接続を閉じたら、作れなかったものとして返す。
	candidatesInFlight map[string]types.ResponseCandidateResult
}

// Stages は、1本の会話セッションを共有する3つのコンポーネントと、会話の時計に渡す処理。
type Stages struct {
	// Session は、接続・切断・張り直しと、接続状態・セッション開始の目印を受け持つ。共有のイベントループもここで動かす。
	Session *graph.Stage
	// Transcription は、音声入力・発話の区切り・世代・書き起こしを受け持つ。
	Transcription *graph.Stage
	// Response は、応答依頼・応答の文章・読み上げ済みの記録を受け持つ。
	Response *graph.Stage
	// Talk は、会話の時計から最後の会話の時刻を受け取る処理。張り直しの判定に使う。
	Talk TalkAction
}

// NewStages は、1本の会話セッションを共有する、セッションの管理（session）・文字起こし（transcription）・応答生成（response）の
// 3つのコンポーネントを作る。イベントループは session 側が動かし、ほかの2つは受けたイベントをそのループへ渡す。
// どのコンポーネントの出入り口を通るかを分けているだけで、状態は共有している。
func NewStages(cfg Config) (Stages, error) {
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
	s := &stage{cfg: cfg, queue: eventqueue.New[incoming](nil), controller: generation.NewController(cfg.Generation), peers: map[string]bool{}, candidatesInFlight: map[string]types.ResponseCandidateResult{}}
	s.session = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), Run: s.run, CloseFn: func() error { return nil }}
	s.transcription = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), CloseFn: func() error { return nil }}
	s.transcription.Run = func(ctx context.Context) { s.forward(ctx, s.transcription) }
	s.response = &graph.Stage{Upstream: make(chan types.Event), Downstream: make(chan types.Event), CloseFn: func() error { return nil }}
	s.response.Run = func(ctx context.Context) { s.forward(ctx, s.response) }
	return Stages{Session: s.session, Transcription: s.transcription, Response: s.response, Talk: TalkAction{s: s}}, nil
}

// TalkAction は、会話の時計（conversationclock）から、会話があるたびにすぐ呼ばれる処理。最後の会話の時刻を、イベントループで更新させる。
// 張り直すかどうかは、イベントループの見回り（tick）が決める。
type TalkAction struct{ s *stage }

// talked は、イベントループへ渡す最後の会話の時刻。
type talked time.Time

func (a TalkAction) After() time.Duration    { return 0 }
func (a TalkAction) Run(ctx context.Context) { a.s.queue.Push(incoming{event: talked(time.Now())}) }

// emit は、イベントの種類に応じて、セッションの管理・文字起こし・応答生成のどれかの出口から出す。
func (s *stage) emit(ctx context.Context, e types.Event) {
	node := s.response
	switch e := e.(type) {
	case types.EventRealtimeStatus:
		node = s.session
	case types.EventGenerationChanged, types.EventSpeechStart, types.EventSpeechEnd, types.EventConversationActive, types.EventUtteranceCommitted:
		node = s.transcription
	case types.EventConversationInput:
		switch {
		case e.Record.Source == types.SessionStartSource:
			node = s.session
		case e.Record.Role == types.RoleUser:
			node = s.transcription
		}
	}
	select {
	case <-ctx.Done():
	case node.Downstream <- e:
	}
}

// forward は、文字起こし側・応答生成側が受けたイベントを、共有のイベントループへ渡す。下流の channel はイベントループが閉じる。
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
	defer close(s.transcription.Downstream)
	defer close(s.session.Downstream)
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
			case types.Event:
				s.handle(ctx, e)
			case time.Time:
				s.tick(ctx, e)
			case talked:
				s.lastTalk = time.Time(e)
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
			s.transport = in.conn
			s.transport.run(ctx, s.queue)
			s.pendingOutput = map[string]bool{}
			s.itemOrder = nil
			s.lastSpoken = types.ConversationRecord{}
			s.responses = map[string]*response{}
			s.items = map[string]*assistantItem{}
			s.previous = map[string]string{}
			s.repairs = map[string]bool{}
			s.commentary = map[string]bool{}
			s.userGenerations = map[string]types.GenerationID{}
			s.pausedSpeech = map[string]bool{}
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
func (s *stage) connect(ctx context.Context) {
	if s.connecting || s.transport != nil {
		return
	}
	s.connecting = true
	s.externalApplied = map[string]bool{}
	s.externalRequested = nil
	s.epoch++
	s.status(ctx, "connecting", "")
	epoch := s.epoch
	go func() {
		t, err := dial(ctx, s.cfg, epoch)
		if ctx.Err() != nil {
			if t != nil {
				t.close()
			}
			return
		}
		s.queue.Push(incoming{epoch: epoch, conn: t, err: err})
	}()
}

// apiError はAPIの失敗を通常の会話記録で知らせ、接続を切り直す。
func (s *stage) apiError(ctx context.Context, err error) {
	s.disconnect(ctx, err)
	s.recordAPIError(ctx, err)
}

func (s *stage) recordAPIError(ctx context.Context, err error) {
	s.saveRecord(ctx, types.ConversationRecord{ID: fmt.Sprintf("%d/api-error/%d", s.epoch, time.Now().UnixNano()), Role: types.RoleSystem,
		Source: types.RealtimeSource, Text: "Realtime APIの呼び出しに失敗しました。", Error: err.Error(), CreatedAt: time.Now()}, false)
}

func (s *stage) disconnect(ctx context.Context, err error) {
	s.epoch++ // キューに残る旧接続のイベントを、その場で失効させる。
	if s.transport != nil {
		s.transport.close()
	}
	s.transport = nil
	s.externalApplied = map[string]bool{}
	s.externalRequested = nil
	s.connecting = false
	s.ready = false
	s.active = ""
	s.speaking = false
	s.awaitingInputCommit = ""
	s.pendingRequests = nil
	s.pendingAudio = nil
	s.repairs = nil
	s.pendingOutput = nil
	s.items = nil
	s.responses = nil
	s.previous = nil
	s.userGenerations = nil
	s.pausedSpeech = nil
	s.itemOrder = nil
	s.failCandidates(ctx)
	// 話し終わりや書き起こしが届かなくなるので、止めていた読み上げを再開する。旧応答の音声は、すぐ後で世代を進めて捨てる。
	s.cfg.Pause.Reset()
	s.status(ctx, "error", err.Error())

	// 接続をまたいだ旧応答を次の世代へ付け替えない。
	if change, ok := s.controller.Start("disconnect/" + strconv.FormatUint(s.epoch, 10)); ok {
		s.emit(ctx, types.EventGenerationChanged{GenerationChanged: change})
	}
}
func (s *stage) handle(ctx context.Context, e types.Event) {
	switch e := e.(type) {
	case types.EventConversationInput:
		// 会話の流れは、応答を求めない記録だけを送ってくる。応答が要るものは頭脳AIが考え、応答依頼として届く。
		s.addContext(e.ConversationInput)
	case types.EventResponseCandidates:
		s.makeCandidates(ctx, e.ResponseCandidatesRequest)
	case types.EventResponseRequest:
		s.pendingRequests = append(s.pendingRequests, e.ResponseRequest)
		if s.transport == nil {
			s.connect(ctx)
		}
		s.maybeRespond(ctx)
	case types.EventRTCPeerOutputSink:
		p := e.RTCPeerOutputSink
		if p.Connected {
			s.peers[p.PeerID] = true
			s.connect(ctx)
		} else {
			delete(s.peers, p.PeerID)
			if len(s.peers) == 0 {
				s.disconnect(ctx, fmt.Errorf("マイク接続が終了しました"))
			}
		}
	case types.EventRTCPeerAudioFrame:
		p := e.RTCPeerAudioFrame
		if s.refreshWakeConversation() {
			return
		}
		if s.cfg.Display != nil {
			// 受け持つ端末が替わったかは、どの端末の音声が届いたときにも確かめる。新しい端末が黙っていても、前の端末の音声を捨てられるように。
			// 前に受け持っていた端末がなければ（起動直後や全端末の切断後）、その後に送った音声はないので捨てない。
			if active := s.cfg.Display.Active(); active != s.inputPeer {
				if s.inputPeer != "" {
					s.discardInput()
				}
				s.inputPeer = active
			}
			if p.PeerID != s.inputPeer {
				return
			}
		}
		pcm := normalizePCM16(p.PCM, p.SampleRate, p.Channels)
		if len(pcm) == 0 {
			return
		}
		if s.transport == nil {
			s.connect(ctx)
		}
		if !s.ready {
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
	s.lastSpoken = types.ConversationRecord{}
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
	s.noticeAwake(ctx)
	if s.refreshWakeMode(ctx) {
		return
	}
	s.refreshWakeConversation()
	s.maybeRespond(ctx)
	if s.speaking || s.active != "" || len(s.pendingRequests) > 0 || len(s.repairs) > 0 || s.hasPendingOutput() {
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
	s.failCandidates(ctx)
	s.externalApplied = map[string]bool{}
	s.externalRequested = nil
	s.awaitingInputCommit = ""
	if s.transport != nil {
		s.transport.close()
	}
	s.transport = nil
	s.ready = false
	s.connecting = false
	s.active = ""
	s.pendingAudio = nil
	s.epoch++
	if len(s.peers) > 0 {
		s.connect(ctx)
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

// saveRecord は、モデルがもう知っている記録を記録係へ保存させる。userAlreadyKnows が false なら画面にも出る。
func (s *stage) saveRecord(ctx context.Context, record types.ConversationRecord, userAlreadyKnows bool) {
	s.emit(ctx, types.EventConversationInput{ConversationInput: types.ConversationInput{Record: record, ModelAlreadyKnows: true, UserAlreadyKnows: userAlreadyKnows}})
}
