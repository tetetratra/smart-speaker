// /ws/chat でサーバーから届くメッセージと、会話の記録の型。
// 値の確認（配列か、整数か）は、受け取った側（sessionReducer）で今と同じ最低限だけ行う。

// ConversationRecord はサーバーが送る会話履歴の記録。表示先は画面側で決める。
export type ConversationRecord = {
  record?: { kind: 'text' } | ConversationMediaRecord
  id: string
  // 入力を受けた時点の値。
  model_already_knows?: boolean
  model_should_respond?: boolean
  user_already_knows?: boolean
  subscribable?: boolean
  realtime_context?: boolean
  role: string
  text?: string
  source: string
  sender?: string
  recipient?: string
  title?: string
  error?: string
  retain_title_only?: boolean
  created_at: string
}

export type ConversationMediaRecord = { kind: 'media'; mediaId: string; mediaType: string; sizeBytes: number }

// サーバーが読み上げの区間を送り始めた（end なら送り終えた）ことを知らせる。
export type PlaybackProgressMessage = {
  type: 'playback_progress'
  generation_id: number
  segment_id: string
  text?: string
  end?: boolean
  // 区間全体の再生時間。
  duration_ms?: number
}

// その世代より古い読み上げを止めたことを知らせる。
export type PlaybackStopMessage = { type: 'playback_stop'; generation_id: number }

// 音声認識（OpenAI Realtime）との接続状態。
export type RealtimeStatusMessage = { type: 'realtime_status'; status: string; message?: string }

export type VADWaitingMessage = { type: 'vad_waiting'; waiting: boolean }

export type SpeechStartMessage = { type: 'speech_start' }
export type SpeechEndMessage = { type: 'speech_end' }
export type ConversationRecordsMessage = { type: 'conversation_records'; records: ConversationRecord[]; current_conversation_start_id?: string }

// Display は /ws/chat に接続中の端末。active は会話の音声（マイク入力と読み上げ）を受け持っている端末、self はこの端末。
export type Display = { name: string; active: boolean; self: boolean }
// 接続中の端末の一覧。接続した直後と、一覧や受け持つ端末が変わるたびに届く。
export type DeviceFeature = 'voice' | 'screen' | 'browser' | 'camera'
export type DeviceEndpoint = { id: string; name: string; self: boolean; priorities: Partial<Record<DeviceFeature, number>> }
export type DeviceRoutes = { devices: DeviceEndpoint[]; features: Record<DeviceFeature, {selected:string; active:string}> }
export type DisplaysMessage = { type: 'displays'; displays: Display[]; device_routes?:DeviceRoutes }

// WebRTC の接続に使うメッセージ。画面の状態には関わらず、peer に渡す。
export type WebRTCSignalMessage =
  | { type: 'webrtc.answer'; sdp?: string }
  | { type: 'webrtc.ice'; candidate?: RTCIceCandidateInit }

export type FrontendVersionMessage = { type: 'frontend_version'; version: string }

export type ServerMessage =
  | FrontendVersionMessage
  | PlaybackProgressMessage
  | PlaybackStopMessage
  | RealtimeStatusMessage
  | VADWaitingMessage
  | SpeechStartMessage
  | SpeechEndMessage
  | ConversationRecordsMessage
  | DisplaysMessage
  | WebRTCSignalMessage

export function isWebRTCSignal(message: { type?: unknown }): message is WebRTCSignalMessage {
  return message.type === 'webrtc.answer' || message.type === 'webrtc.ice'
}
