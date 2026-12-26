import { createContext, useCallback, useEffect, useLayoutEffect, useState, useSyncExternalStore } from 'react'
import { effectiveOrientation, orientationStorageKey, parseOrientationPreference, type OrientationPreference, type ScreenOrientation } from './screenOrientation.ts'

// 通常のCSSと、隔離されたHTMLボードに同じ有効な向きを渡す。
export const ScreenOrientationContext = createContext<ScreenOrientation>('landscape')

let portraitMedia: MediaQueryList | undefined
const media = () => portraitMedia ??= window.matchMedia('(orientation: portrait)')
const isPortrait = () => media().matches
const subscribe = (notify: () => void) => {
  media().addEventListener('change', notify)
  return () => media().removeEventListener('change', notify)
}

function readPreference(): OrientationPreference {
  try { return parseOrientationPreference(window.localStorage.getItem(orientationStorageKey)) }
  catch { return 'auto' }
}

// Appが一度だけ持つ設定。同じブラウザ・オリジン内では別タブでも設定を共有する。
export function useScreenOrientation() {
  const [preference, setPreference] = useState(readPreference)
  const devicePortrait = useSyncExternalStore(subscribe, isPortrait)
  const direction = effectiveOrientation(preference, devicePortrait)
  useLayoutEffect(() => {
    document.documentElement.dataset.screenOrientation = direction
  }, [direction])
  useEffect(() => {
    const onStorage = (event: StorageEvent) => {
      if (event.key === orientationStorageKey || event.key === null) setPreference(readPreference())
    }
    window.addEventListener('storage', onStorage)
    return () => window.removeEventListener('storage', onStorage)
  }, [])
  const choose = useCallback((next: OrientationPreference) => {
    setPreference(next)
    try { window.localStorage.setItem(orientationStorageKey, next) } catch { /* 保存できないブラウザでも現在の画面は切り替える。 */ }
  }, [])
  return { preference, direction, choose }
}
export type ScreenOrientationState = ReturnType<typeof useScreenOrientation>
