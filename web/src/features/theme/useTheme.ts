import { useCallback, useEffect, useRef, useState } from 'react'
import { wsURL } from '../../shared/backend'
import { createSocket, type Socket } from '../../shared/socket'

export type ThemeMode = 'light' | 'dark'

export type ThemeState = {
  // サーバーとつながっていない間は undefined。
  mode?: ThemeMode
  error: string
  save: (mode: ThemeMode) => void
}

// 画面の色をサーバーから購読し、<html data-theme> に反映する。
// スケジュールなどで切り替わったときも、すべての画面に同じ値が届く。
export function useTheme(): ThemeState {
  const [mode, setMode] = useState<ThemeMode>()
  const [error, setError] = useState('')
  const socketRef = useRef<Socket | null>(null)

  useEffect(() => {
    const socket = createSocket(wsURL('/ws/theme'), {
      onMessage: (next: { type?: string; mode?: string; error?: string }) => {
        if (next.type !== 'theme' || (next.mode !== 'light' && next.mode !== 'dark')) return
        setMode(next.mode)
        setError(next.error || '')
      },
      // つなぎ直す間は最後に届いた色のままにする。
      onClose: () => setError('テーマ設定に再接続しています'),
      retryDelay: () => 2000,
    })
    socketRef.current = socket
    return () => {
      socketRef.current = null
      socket.close()
    }
  }, [])

  useEffect(() => {
    if (!mode) return
    document.documentElement.dataset.theme = mode
    // ブラウザの枠（アドレスバーなど）の色も背景に合わせる。
    const background = getComputedStyle(document.documentElement).getPropertyValue('--live-bg').trim()
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', background)
  }, [mode])

  const save = useCallback((next: ThemeMode) => {
    socketRef.current?.send({ type: 'set_theme', mode: next })
  }, [])

  return { mode, error, save }
}
