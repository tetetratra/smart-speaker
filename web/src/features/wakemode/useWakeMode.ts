import { useCallback, useEffect, useRef, useState } from 'react'
import { wsURL } from '../../shared/backend'
import { createSocket, type Socket } from '../../shared/socket'
import { requireWake, wake as wakeNow } from './api'

// awakeは半覚醒で、最後の会話から3分は通常どおり会話できる状態。
export type WakeMode = { required: boolean, awake: boolean }

export type WakeModeState = {
  // サーバーとつながっていない間は undefined。
  mode?: WakeMode
  error: string
  pending: boolean
  save: (required: boolean) => void
  // まどろみをonにしたうえで、通常どおり会話できる半覚醒状態にする。
  wake: () => Promise<void>
}

// まどろみ設定をサーバーから購読する。メイン画面（キャラクターエリアの暗さ）と設定画面（トグル）で共有する。
export function useWakeMode(connected: boolean): WakeModeState {
  const [mode, setMode] = useState<WakeMode>()
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  const socketRef = useRef<Socket | null>(null)
  const openRef = useRef(false)
  const writing = useRef(false)
  const modeRef = useRef<WakeMode>()
  modeRef.current = mode

  // 接続したら会話を始められるようにする。設定の受信前でも、API側がまどろみオンの場合だけ半覚醒にする。
  useEffect(() => {
    if (!connected) return
    void wakeNow().catch((err: unknown) => {
      setError(err instanceof Error ? err.message : '半覚醒にできませんでした')
    })
  }, [connected])

  useEffect(() => {
    const socket = createSocket(wsURL('/ws/wake-mode'), {
      onOpen: () => { openRef.current = true },
      onMessage: (next: { type?: string; required?: boolean; awake?: boolean; error?: string }) => {
        if (next.type !== 'wake_mode' && next.type !== 'wake_mode_result') return
        if (typeof next.required !== 'boolean' || typeof next.awake !== 'boolean') return
        setMode({ required: next.required, awake: next.awake })
        if (next.type === 'wake_mode_result') {
          writing.current = false
          setPending(false)
          setError(next.error || '')
        } else if (!writing.current) {
          setError('')
        }
      },
      onClose: () => {
        openRef.current = false
        writing.current = false
        setPending(false)
        setMode(undefined)
        setError('まどろみ設定に再接続しています')
      },
      retryDelay: () => 2000,
    })
    socketRef.current = socket
    return () => {
      socketRef.current = null
      openRef.current = false
      socket.close()
    }
  }, [])

  const save = useCallback((required: boolean) => {
    const socket = socketRef.current
    if (writing.current || !socket || !openRef.current) return
    writing.current = true
    setPending(true)
    setError('')
    socket.send({ type: 'set_wake_mode', required })
  }, [])

  // まどろみをonにすると会話中の状態が解除されるため、onにし終えてから会話中にする。
  // 順番を保証するため、応答を待てるHTTPのAPIを使う。結果の状態はWebSocketで届く。
  const wake = useCallback(async () => {
    try {
      if (!modeRef.current?.required) await requireWake()
      await wakeNow()
    } catch (err) {
      setError(err instanceof Error ? err.message : '半覚醒にできませんでした')
    }
  }, [])

  return { mode, error, pending, save, wake }
}
