import { useCallback, useEffect, useState } from 'react'

// Screen は画面の種類。live は音声会話をするアプリ画面。
export type Screen = 'live' | 'chat' | 'memory' | 'globalstate' | 'schedules' | 'actions' | 'settings' | 'history' | 'usage' | 'shell'

// 画面を足すときは、ここにパスを追加する。
const routes: Record<Screen, string> = {
  live: '/app',
  chat: '/chat',
  memory: '/memory',
  globalstate: '/global-states',
  actions: '/actions',
  schedules: '/schedules',
  settings: '/settings',
  usage: '/usage',
  history: '/history',
  shell: '/shell',
}

// 画面はパスだけで決める。/ と未知のパスはメイン画面として扱う。
export function screenFromLocation(pathname: string): Screen {
  const path = pathname.replace(/\/+$/, '')
  return (Object.keys(routes) as Screen[]).find(screen => routes[screen] === path) ?? 'live'
}

// 画面URLを作る。画面指定に使っていたuiを除き、絞り込みなどのクエリは残す。
export function screenURL(screen: Screen, search: string): string {
  const params = new URLSearchParams(search)
  params.delete('ui')
  const nextQuery = params.toString()
  return nextQuery ? `${routes[screen]}?${nextQuery}` : routes[screen]
}

// useScreen は今の画面と navigate を返す。画面移動は会話履歴に記録しない。
export function useScreen(): [Screen, (screen: Screen) => void] {
  const [screen, setScreen] = useState<Screen>(() => screenFromLocation(window.location.pathname))
  useEffect(() => {
    const sync = () => {
      const next = screenFromLocation(window.location.pathname)
      // Viteでの起動や古いURLからの移動でも、画面パスを正規化して履歴を増やさない。
      const url = screenURL(next, window.location.search) + window.location.hash
      if (url !== window.location.pathname + window.location.search + window.location.hash) {
        window.history.replaceState(window.history.state, '', url)
      }
      setScreen(next)
    }
    sync()
    window.addEventListener('popstate', sync)
    return () => window.removeEventListener('popstate', sync)
  }, [])
  const navigate = useCallback((next: Screen) => {
    if (next === screenFromLocation(window.location.pathname)) return
    window.history.pushState({}, '', screenURL(next, window.location.search))
    setScreen(next)
  }, [])
  return [screen, navigate]
}
