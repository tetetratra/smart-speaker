import { useCallback, useEffect, useState } from 'react'
import { requestJSON } from '../shared/backend.ts'

// Screen は画面の種類。live はメイン画面。
export type Screen = 'live' | 'memory' | 'scenes' | 'schedules' | 'actions' | 'settings' | 'participants'

// 画面と URL の対応。画面は ?ui=<ui> で開く。古いパス（/memory など）で開いた場合も受け付ける。
// 画面を足すときは、ここに 1 行足す。
const routes: { screen: Exclude<Screen, 'live'>; ui: string; path: string }[] = [
  { screen: 'memory', ui: 'memory', path: '/memory' },
  { screen: 'scenes', ui: 'scenes', path: '/scenes' },
  { screen: 'actions', ui: 'actions', path: '/actions' },
  { screen: 'schedules', ui: 'schedules', path: '/schedules' },
  { screen: 'settings', ui: 'settings', path: '/settings' },
  { screen: 'participants', ui: 'participants', path: '/participants' },
]

// ツール結果の差分を受け取ったときだけ切り替える。保存済みの履歴からは復元しない。
export function screenFromMessage(message: unknown): Screen | undefined {
  if (!message || typeof message !== 'object' || !('type' in message) || message.type !== 'conversation_records'
    || !('records' in message) || !Array.isArray(message.records)) return
  let screen: Screen | undefined
  for (const record of message.records) {
    if (record?.role !== 'tool' || record.source !== 'navigate_screen' || record.error || typeof record.output !== 'string') continue
    try {
      const output = JSON.parse(record.output)
      if (output?.requested === true && !output.error
        && (output.screen === 'live' || routes.some(route => route.screen === output.screen))) screen = output.screen
    } catch {
      // 不正な結果は画面切り替えに使わない。
    }
  }
  return screen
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

// useScreen は今の画面と navigate を返す。AI による切替は manual=false とし、手操作だけを記録する。
// ブラウザの戻る・進むも手操作として扱う。
export function useScreen(): [Screen, (screen: Screen, manual?: boolean) => void] {
  const [screen, setScreen] = useState<Screen>(() => screenFromLocation(window.location.search, window.location.pathname))
  useEffect(() => {
    const onPopState = () => {
      const next = screenFromLocation(window.location.search, window.location.pathname)
      if (next === screen) return
      setScreen(next)
      reportNavigation(next)
    }
    window.addEventListener('popstate', onPopState)
    return () => window.removeEventListener('popstate', onPopState)
  }, [screen])
  const navigate = useCallback((next: Screen, manual = true) => {
    if (next === screenFromLocation(window.location.search, window.location.pathname)) return
    window.history.pushState({}, '', screenURL(next, window.location.search))
    setScreen(next)
    if (manual) reportNavigation(next)
  }, [])
  return [screen, navigate]
}

function reportNavigation(screen: Screen) {
  void requestJSON('/api/navigation', '画面移動を記録できませんでした', { method: 'POST', body: { screen } })
    .catch((error: unknown) => console.error(error))
}
