import { useCallback, useEffect, useReducer, useRef } from 'react'
import { createVoiceSession, type VoiceSession } from './voiceSession'
import { bubbleTimeoutMs, initialSessionState, sessionReducer, type SessionState } from './sessionReducer'
import { refreshDisplayNameCookie } from '../display/displayName'

declare const __FRONTEND_VERSION__: string

// useVoiceSession は音声接続（createVoiceSession）を持ち、その出来事から画面に出す会話の状態を作る。
// volume は再生音量の倍率。onRawMessage には受け取ったメッセージを加工前のまま渡す。
export function useVoiceSession(volume: number, onRawMessage: (message: unknown) => void): {
  state: SessionState
  connect: () => void
  disconnect: () => void
  selectDisplay: (name: string) => void
  setDisplayName: (name: string) => void
} {
  const [state, dispatch] = useReducer(sessionReducer, undefined, initialSessionState)
  const sessionRef = useRef<VoiceSession | null>(null)
  // 最新のものを ref 経由で呼び、セッションを作り直さない。
  const onRawMessageRef = useRef(onRawMessage)
  onRawMessageRef.current = onRawMessage
  const volumeRef = useRef(volume)
  volumeRef.current = volume

  useEffect(() => {
    const session = createVoiceSession({
      initialVolume: volumeRef.current,
      frontendVersion: __FRONTEND_VERSION__,
      onVersionMismatch: () => window.location.reload(),
      onEvent: dispatch,
      onRawMessage: (message) => onRawMessageRef.current(message),
      beforeConnect: refreshDisplayNameCookie,
    })
    sessionRef.current = session
    session.connect()
    return () => {
      session.disconnect()
      sessionRef.current = null
    }
  }, [])

  useEffect(() => {
    sessionRef.current?.setVolume(volume)
  }, [volume])

  // 新しい発話や読み上げで期限を更新し、発話中・再生中は止める。
  const { utterance, speech, waitingForResponse, speaking, mic } = state
  useEffect(() => {
    const bubble = { utterance, speech, waitingForResponse }
    const timeout = bubbleTimeoutMs({ ...bubble, speaking, mic })
    if (timeout === undefined) return
    const timer = window.setTimeout(() => dispatch({ type: 'bubble_timeout', bubble }), timeout)
    return () => window.clearTimeout(timer)
  }, [utterance, speech, waitingForResponse, speaking, mic])

  const connect = useCallback(() => sessionRef.current?.connect(), [])
  const disconnect = useCallback(() => sessionRef.current?.disconnect(), [])
  const selectDisplay = useCallback((name: string) => sessionRef.current?.selectDisplay(name), [])
  const setDisplayName = useCallback((name: string) => sessionRef.current?.setDisplayName(name), [])
  return { state, connect, disconnect, selectDisplay, setDisplayName }
}
