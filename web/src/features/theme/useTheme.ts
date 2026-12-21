import { useCallback, useEffect, useState } from 'react'
import type { ScreenConnection } from '../../shared/useMessageListeners'

export type ThemeMode = 'light' | 'dark'

export type ThemeState = {
  // 切断しても最後に受け取ったテーマを表示する。初回の受信までは undefined。
  mode?: ThemeMode
  canSave: boolean
  error: string
  save: (mode: ThemeMode) => void
}

// 画面の色をサーバーから購読し、<html data-theme> に反映する。
export function useTheme({ connected, listen, send }: ScreenConnection): ThemeState {
  const [mode, setMode] = useState<ThemeMode>()
  const [ready, setReady] = useState(false)
  const [error, setError] = useState('')
  useEffect(() => listen('theme', ({ mode: next }) => {
    if (next !== 'light' && next !== 'dark') return
    setMode(next)
    setReady(true)
  }), [listen])
  useEffect(() => listen('theme_result', ({ mode: next, error: message }) => {
    if (next === 'light' || next === 'dark') setMode(next)
    setError(typeof message === 'string' ? message : '')
  }), [listen])
  useEffect(() => {
    if (!connected) {
      setReady(false)
      setError('')
    }
  }, [connected])
  useEffect(() => {
    if (!mode) return
    document.documentElement.dataset.theme = mode
    // ブラウザの枠（アドレスバーなど）の色も背景に合わせる。
    const background = getComputedStyle(document.documentElement).getPropertyValue('--live-bg').trim()
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', background)
  }, [mode])

  const canSave = connected && ready
  const save = useCallback((next: ThemeMode) => {
    if (canSave) send({ type: 'set_theme', mode: next })
  }, [canSave, send])

  return { mode, canSave, error, save }
}
