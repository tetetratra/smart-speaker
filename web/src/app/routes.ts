import { useCallback, useEffect, useState } from 'react'

// ホワイトボード専用画面は通常画面の切替先に含めず、URLのパスだけで開く。
export function isWhiteboardPath(pathname: string): boolean {
  return pathname === '/whiteboard' || pathname === '/whiteboard/'
}

// Screen は画面の種類。live はメイン画面。
export type Screen = 'live' | 'memory' | 'schedules' | 'actions' | 'settings' | 'history' | 'usage' | 'shell'

// 画面と URL の対応。画面は ?ui=<ui> で開く。古いパス（/memory など）で開いた場合も受け付ける。
// 画面を足すときは、ここに 1 行足す。
const routes: { screen: Exclude<Screen, 'live'>; ui: string; path: string }[] = [
  { screen: 'memory', ui: 'memory', path: '/memory' },
  { screen: 'actions', ui: 'actions', path: '/actions' },
  { screen: 'schedules', ui: 'schedules', path: '/schedules' },
  { screen: 'settings', ui: 'settings', path: '/settings' },
  { screen: 'usage', ui: 'usage', path: '/usage' },
  { screen: 'history', ui: 'history', path: '/history' },
  { screen: 'shell', ui: 'shell', path: '/shell' },
]

// 履歴の再取得では移動せず、WebSocket の画面切替メッセージだけを受け付ける。
export function screenFromMessage(message: unknown): Screen | undefined {
  if (!message || typeof message !== 'object' || !('type' in message) || message.type !== 'screen_navigation'
    || !('screen' in message)) return
  const screen = message.screen
  return screen === 'live' ? screen : routes.find(route => route.screen === screen)?.screen
}

// screenFromLocation は URL のクエリとパスから画面を決める。?ui= をパスより優先する。
export function screenFromLocation(search: string, pathname: string): Screen {
  const ui = new URLSearchParams(search).get('ui')
  return routes.find(route => route.ui === ui)?.screen
    ?? routes.find(route => pathname.startsWith(route.path))?.screen
    ?? 'live'
}

// screenURL は画面を開く URL を返す。ui 以外のクエリはそのまま残す。
export function screenURL(screen: Screen, search: string): string {
  const params = new URLSearchParams(search)
  const ui = routes.find(route => route.screen === screen)?.ui
  if (ui) {
    params.set('ui', ui)
  } else {
    params.delete('ui')
  }
  const query = params.toString()
  return query ? `/?${query}` : '/'
}

// useScreen は今の画面と navigate を返す。画面移動は会話履歴に記録しない。
export function useScreen(): [Screen, (screen: Screen) => void] {
  const [screen, setScreen] = useState<Screen>(() => screenFromLocation(window.location.search, window.location.pathname))
  useEffect(() => {
    const onPopState = () => {
      const next = screenFromLocation(window.location.search, window.location.pathname)
      if (next === screen) return
      setScreen(next)
    }
    window.addEventListener('popstate', onPopState)
    return () => window.removeEventListener('popstate', onPopState)
  }, [screen])
  const navigate = useCallback((next: Screen) => {
    if (next === screenFromLocation(window.location.search, window.location.pathname)) return
    window.history.pushState({}, '', screenURL(next, window.location.search))
    setScreen(next)
  }, [])
  return [screen, navigate]
}
