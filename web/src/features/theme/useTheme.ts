import { useCallback, useEffect, useState } from 'react'
import type { useScreenSocket } from '../../shared/useScreenSocket'

export type ThemeMode = 'light' | 'dark'

export type ThemeState = {
  // サーバーとつながっていない間は undefined。
  mode?: ThemeMode
  error: string
  save: (mode: ThemeMode) => void
}

// 画面の色をサーバーから購読し、<html data-theme> に反映する。
// スケジュールなどで切り替わったときも、すべての画面に同じ値が届く。
export function useTheme(screen: ReturnType<typeof useScreenSocket>): ThemeState {
  const [mode, setMode] = useState<ThemeMode>()
  const [error, setError] = useState('')
  useEffect(() => screen.listen(next => {
    // つなぎ直す間は最後に届いた色のままにする。
    if (!next) { setError('テーマ設定に再接続しています'); return }
    if (next.type !== 'theme' || (next.mode !== 'light' && next.mode !== 'dark')) return
    setMode(next.mode)
    setError(next.error || '')
  }), [screen])

  useEffect(() => {
    if (!mode) return
    document.documentElement.dataset.theme = mode
    // ブラウザの枠（アドレスバーなど）の色も背景に合わせる。
    const background = getComputedStyle(document.documentElement).getPropertyValue('--live-bg').trim()
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', background)
  }, [mode])

  const save = useCallback((next: ThemeMode) => {
    screen.send({ type: 'set_theme', mode: next })
  }, [screen])

  return { mode, error, save }
}
