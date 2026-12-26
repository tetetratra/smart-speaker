import type { ConversationRecord, Display } from './protocol.ts'
import type { AudioSource } from './extensionAudio.ts'

// 画面に出す会話の状態を、受信メッセージと接続の出来事から作る純粋関数。
// 世代番号（サーバーが応答ごとに振る番号。割り込まれると次の番号になる）の新旧は、ここ 1 か所で判定する。

export type ConnectionStatus = 'offline' | 'connecting' | 'online'
// WebSocketの状態やサーバー側の認識状態とは別に、手元のWebRTCを示す。
export type AudioConnectionStatus = 'offline' | 'connecting' | 'online' | 'failed'
// マイクの状態。detecting は話し声を検出している間。
export type MicStatus = 'idle' | 'detecting'
// 音声認識の状態。
export type RecognitionStatus = 'stopped' | 'connecting' | 'idle' | 'recognizing' | 'finalizing' | 'done' | 'error'

// PlaybackSpeech はサーバーが送り始めた読み上げの区間。
export type PlaybackSpeech = {
  generationId: number
  segmentId: string
  text: string
  // 区間全体の再生時間。吹き出しを再生終了に合わせてスクロールするのに使う。
  durationMs?: number
}

// Utterance は吹き出しに出すユーザーの発話。世代のない発話は generationId が undefined。
export type Utterance = { text: string; generationId?: number }

export type SessionState = {
  connection: ConnectionStatus
  audioSource: AudioSource
  audioConnection: AudioConnectionStatus
  mic: MicStatus
  recognition: RecognitionStatus
  vadWaiting: boolean
  // 受け取った中で最も新しい世代。接続ごとに 0 から数え直す（サーバーの再起動で番号が戻るため）。
  generation: number
  utterance?: Utterance
  // 期限が来た表示を、前の世代の遅い書き起こしで戻さない。
  utteranceFloor: number
  // 最後に再生を始めた読み上げ区間。停止後も、吹き出しが消えるまでは表示用に残す。
  speech?: PlaybackSpeech
  // 読み上げ中かどうか。吹き出しを光らせるのに使う。
  speaking: boolean
  // 返答待ちでは、吹き出しを通常より長く残す。
  waitingForResponse: boolean
  // 会話履歴に出す全記録。接続し直しても消さない（再接続時にサーバーが送り直し、同じ ID は上書きされる）。
  records: Map<string, ConversationRecord>
  currentConversationStartId?: string
  // 接続中の端末の一覧。接続していない間は空。
  displays: Display[]
}

// SessionEvent は接続の出来事と、受け取ったメッセージ。
export type SessionEvent =
  // 接続を試み始めた（手動・自動再接続とも）。
  | { type: 'connecting'; audioSource?: AudioSource }
  // ソケットが開いた。
  | { type: 'open' }
  | { type: 'audio_source'; source: AudioSource }
  | { type: 'audio_connection'; status: AudioConnectionStatus }
  // マイクを取り、WebRTC の接続を始められた。
  | { type: 'mic_ready' }
  // マイクを取れなかった、または WebRTC の接続を始められなかった。ソケットは開いたまま。
  | { type: 'mic_failed' }
  // ソケットが閉じた（自動再接続を待つ）。
  | { type: 'closed' }
  // 手動で切断した。
  | { type: 'disconnected' }
  | { type: 'bubble_timeout'; bubble: BubbleDeadline }
  | { type: 'message'; message: any }

export function initialSessionState(): SessionState {
  return {
    connection: 'offline',
    audioSource: 'local',
    audioConnection: 'offline',
    mic: 'idle',
    recognition: 'stopped',
    vadWaiting: false,
    generation: 0,
    utterance: undefined,
    utteranceFloor: 0,
    speech: undefined,
    speaking: false,
    waitingForResponse: false,
    records: new Map(),
    displays: [],
  }
}

// 表示を消しても、ホワイトボードと会話履歴は残す。
const emptyBubble = { utterance: undefined, speech: undefined, speaking: false, waitingForResponse: false }

export type BubbleDeadline = Pick<SessionState, 'utterance' | 'speech' | 'waitingForResponse'>

export function bubbleTimeoutMs(state: BubbleDeadline & Pick<SessionState, 'speaking' | 'mic'>): number | undefined {
  if (state.speaking || state.mic === 'detecting' || (!state.utterance && !state.speech)) return undefined
  // 無視された発話や無回答では再生通知が来ない。そうした場合も表示を残し続けない。
  return state.waitingForResponse ? 30_000 : 3_000
}

export function sessionReducer(state: SessionState, event: SessionEvent): SessionState {
  switch (event.type) {
    case 'connecting':
      return { ...state, ...emptyBubble, connection: 'connecting', audioSource: event.audioSource ?? state.audioSource, audioConnection: (event.audioSource ?? state.audioSource) === 'local' ? 'connecting' : 'offline', currentConversationStartId: undefined, vadWaiting: false, generation: 0, utteranceFloor: 0, mic: 'idle', recognition: 'connecting' }
    case 'open':
      return { ...state, connection: 'online' }
    case 'audio_source':
      return { ...state, audioSource: event.source, audioConnection: event.source === 'local' && state.connection !== 'offline' ? 'connecting' : 'offline' }
    case 'audio_connection':
      return { ...state, audioConnection: event.status }
    case 'mic_ready':
      return { ...state, mic: 'idle', recognition: 'idle' }
    case 'mic_failed':
      return { ...state, audioConnection: 'failed', mic: 'idle', recognition: 'stopped' }
    case 'closed':
    case 'disconnected':
      return { ...state, ...emptyBubble, connection: 'offline', audioConnection: 'offline', vadWaiting: false, mic: 'idle', recognition: 'stopped', displays: [] }
    case 'message':
      return reduceMessage(state, event.message)
    case 'bubble_timeout':
      // 古いタイマーが既に発火していた場合も、あとから出た吹き出しは消さない。
      if (event.bubble.utterance !== state.utterance || event.bubble.speech !== state.speech ||
          event.bubble.waitingForResponse !== state.waitingForResponse || bubbleTimeoutMs(state) === undefined) return state
      return { ...state, ...emptyBubble, utteranceFloor: state.generation }
  }
}

function reduceMessage(previous: SessionState, message: any): SessionState {
  if (!message || typeof message !== 'object') return previous
  const generation = Number.isSafeInteger(message.generation_id) ? message.generation_id as number : undefined
  // 届いたメッセージの世代が新しければ、今の世代を進める。古い世代かどうかは、進める前の世代と比べる。
  const state = generation !== undefined && generation > previous.generation ? { ...previous, generation } : previous
  switch (message.type) {
    case 'playback_progress': {
      if (generation === undefined || generation < previous.generation) return state
      if (message.end) return { ...state, speaking: false, waitingForResponse: false }
      // 送り始めの知らせで表示する。実際の再生とは受信バッファの分だけずれる。
      if (typeof message.text === 'string' && message.text.trim()) {
        const speech = { generationId: generation, segmentId: String(message.segment_id ?? ''), text: message.text, durationMs: message.duration_ms }
        return { ...state, speaking: true, speech, waitingForResponse: false }
      }
      return state
    }
    case 'playback_stop': {
      if (generation === undefined || generation < previous.generation) return state
      // 音声の停止で表示済みの文章は消さない。古い世代から遅れて届く読み上げは playback_progress で捨てる。
      return { ...state, speaking: false }
    }
    case 'vad_waiting':
      if (typeof message.waiting !== 'boolean') return state
      // 後段から発話終了が届かず待機へ戻ったときも、古い認識中の表示を残さない。
      return message.waiting ? { ...state, vadWaiting: true, mic: 'idle', recognition: 'idle' } : { ...state, vadWaiting: false }
    case 'realtime_status': {
      const recognition: RecognitionStatus = message.status === 'connected' ? 'idle' : message.status === 'error' ? 'error' : 'connecting'
      return { ...state, recognition,
        ...(message.status !== 'connected' ? { mic: 'idle' as const, vadWaiting: false, speaking: false, waitingForResponse: false } : {}),
      }
    }
    case 'speech_start':
      // 音声の検出だけでは文章が増えていないため、非表示や返答待ちの状態は変えない。
      return { ...state, mic: 'detecting', recognition: 'recognizing' }
    case 'speech_end':
      return { ...state, mic: 'idle', recognition: 'finalizing' }
    case 'user_utterance':
      return reduceUtterance(state, message.text, generation)
    case 'conversation_records': {
      if (!Array.isArray(message.records)) return state
      const start = typeof message.current_conversation_start_id === "string" && message.current_conversation_start_id || undefined
      return reduceRecords(state, message.records as ConversationRecord[], start)
    }
    case 'displays': {
      if (!Array.isArray(message.displays)) return state
      const displays = message.displays as Display[]
      if (state.displays.some(display => display.active) && !displays.some(display => display.active)) {
        return { ...state, ...emptyBubble, utteranceFloor: state.generation, mic: 'idle', displays }
      }
      return { ...state, displays }
    }
    default:
      return state
  }
}

// 履歴を受信・再取得しても、音声の吹き出しは更新しない。
function reduceRecords(state: SessionState, records: ConversationRecord[], start?: string): SessionState {
  if (records.length === 0) return state
  const merged = new Map(state.records)
  for (const record of records) merged.set(record.id, record)
  return { ...state, records: merged, currentConversationStartId: start ?? state.currentConversationStartId }
}

function reduceUtterance(state: SessionState, text: unknown, generation?: number): SessionState {
  if (typeof text !== 'string' || !text.trim()) return state
  const recordGeneration = generation ?? 0
  // 返答を開始して世代が進んだ直後でも、その返答のきっかけになった発話は表示する。
  if (recordGeneration < Math.max(state.utteranceFloor, state.generation - 1) ||
      recordGeneration < (state.utterance?.generationId ?? 0)) return state
  return {
    ...state,
    utterance: { text, generationId: generation || undefined },
    ...(recordGeneration >= state.generation && state.mic !== 'detecting'
      ? { recognition: 'done' as const, waitingForResponse: true } : {}),
  }
}

export type Bubble = {
  user: string
  assistant: string
  // 吹き出しに出している読み上げ区間。区間が変わるたびに再生時間に合わせて自動スクロールする。
  speech?: PlaybackSpeech
  visible: boolean
}

// 発話は振り分け前の世代で記録されるので、表示を今の世代に限定しない。
export function bubbleOf(state: SessionState): Bubble {
  const user = state.utterance?.text ?? ''
  const speech = state.speech
  const assistant = speech?.text ?? ''
  return { user, assistant, speech, visible: Boolean(user || assistant) }
}
