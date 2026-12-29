import { useCallback, useEffect, useState } from 'react'

import { screenFromLocation, screenURL, type Screen } from './routePaths.ts'
export { screenFromLocation, screenURL, type Screen } from './routePaths.ts'

// useScreen は今の画面と navigate を返す。画面移動は会話履歴に記録しない。
export function useScreen(embedded = false): [Screen, (screen: Screen) => void] {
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
    if (embedded) window.history.replaceState({}, '', screenURL(next, window.location.search))
    else window.history.pushState({}, '', screenURL(next, window.location.search))
    setScreen(next)
  }, [embedded])
  return [screen, navigate]
}
