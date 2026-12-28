import { useCallback, useEffect, useLayoutEffect, useState } from 'react'
import { audioPreferenceKey, audioPreferenceOnEntry, initialAudioPreference } from './audioPreference'
import type { Screen } from '../../app/routes'

export function useAudioPreference(screen: Screen) {
  const [enabled, setEnabled] = useState(() => {
    try { return initialAudioPreference(localStorage.getItem(audioPreferenceKey), screen) }
    catch { return initialAudioPreference(null, screen) }
  })
  const [previousScreen, setPreviousScreen] = useState(screen)
  if (previousScreen !== screen) {
    setPreviousScreen(screen)
    const automatic = audioPreferenceOnEntry(screen)
    if (automatic !== undefined) setEnabled(automatic)
  }
  useLayoutEffect(() => {
    try { localStorage.setItem(audioPreferenceKey, String(enabled)) } catch { /* 保存できない場合はページ内だけ有効。 */ }
  }, [enabled])
  useEffect(() => {
    const sync = (event: StorageEvent) => {
      if (event.key === audioPreferenceKey || event.key === null) {
        try { setEnabled(localStorage.getItem(audioPreferenceKey) === 'true') } catch { setEnabled(false) }
      }
    }
    window.addEventListener('storage', sync)
    return () => window.removeEventListener('storage', sync)
  }, [])
  const save = useCallback((next: boolean) => setEnabled(next), [])
  return [enabled, save] as const
}
