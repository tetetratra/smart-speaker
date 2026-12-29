import { useCallback, useEffect, useRef, useState } from 'react'
import type { ScreenConnection } from '../../shared/useMessageListeners'
import { requireWake, wake as wakeNow } from './api'

// awakeは半覚醒で、最後の会話から3分は通常どおり会話できる状態。
export type WakeMode = { required: boolean, awake: boolean }

export type WakeModeState = {
  // 切断しても最後に受け取った設定を表示する。初回の受信までは undefined。
  mode?: WakeMode
  canSave: boolean
  error: string
  pending: boolean
  save: (required: boolean) => void
  // まどろみをonにしたうえで、通常どおり会話できる半覚醒状態にする。
  wake: () => Promise<void>
}

// まどろみ設定をサーバーから購読する。メイン画面（設定ボタンの色）と設定画面（トグル）で共有する。
export function useWakeMode({ connected, listen, send }: ScreenConnection, wakeOnConnect = true): WakeModeState {
  const [mode, setMode] = useState<WakeMode>()
  const [ready, setReady] = useState(false)
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  const writing = useRef(false)

  // 接続したら会話を始められるようにする。設定の受信前でも、API側がまどろみオンの場合だけ半覚醒にする。
  useEffect(() => {
    if (!connected) {
      setReady(false)
      writing.current = false
      setPending(false)
      setError('')
      return
    }
    if (!wakeOnConnect) return
    void wakeNow().catch((err: unknown) => {
      setError(err instanceof Error ? err.message : '半覚醒にできませんでした')
    })
  }, [connected, wakeOnConnect])
  useEffect(() => listen('wake_mode', ({ required, awake }) => {
    if (typeof required !== 'boolean' || typeof awake !== 'boolean') return
    setMode({ required, awake })
    setReady(true)
  }), [listen])
  useEffect(() => listen('wake_mode_result', ({ required, awake, error: message }) => {
    if (typeof required === 'boolean' && typeof awake === 'boolean') setMode({ required, awake })
    writing.current = false
    setPending(false)
    setError(typeof message === 'string' ? message : '')
  }), [listen])

  const canSave = connected && ready
  const save = useCallback((required: boolean) => {
    if (writing.current || !canSave) return
    writing.current = true
    setPending(true)
    setError('')
    send({ type: 'set_wake_mode', required })
  }, [canSave, send])

  // まどろみをonにし終えてから半覚醒にする。順番を保証するため、応答を待てる HTTP API を使う。
  const wake = useCallback(async () => {
    try {
      // 切断中は他端末で変わっているかもしれないので、最後に見た値では判断しない。
      if (!canSave || !mode?.required) await requireWake()
      await wakeNow()
    } catch (err) {
      setError(err instanceof Error ? err.message : '半覚醒にできませんでした')
    }
  }, [canSave, mode?.required])

  return { mode, canSave, error, pending, save, wake }
}
