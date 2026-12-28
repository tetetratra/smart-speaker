import { useCallback, useLayoutEffect, useState } from 'react'
import { audioPreferenceKey, audioPreferenceOnEntry, initialAudioPreference } from './audioPreference'
import type { Screen } from '../../app/routes'

export function useAudioPreference(screen: Screen) {
  const [enabled, setEnabled] = useState(() => {
    try { return initialAudioPreference(localStorage.getItem(audioPreferenceKey), screen, sessionStorage.getItem(audioPreferenceKey)) }
    catch { return initialAudioPreference(null, screen) }
  })
  const [previousScreen, setPreviousScreen] = useState(screen)
  if (previousScreen !== screen) {
    setPreviousScreen(screen)
    const automatic = audioPreferenceOnEntry(screen)
    if (automatic !== undefined) setEnabled(automatic)
  }
  useLayoutEffect(() => {
    // 画面による自動切替は現在のタブだけに作用し、他のタブのマイクを操作しない。
    // 同じタブの設定画面を再読み込みした場合も、この状態を維持する。
    try { sessionStorage.setItem(audioPreferenceKey, String(enabled)) } catch { /* 保存できない場合はページ内だけ有効。 */ }
  }, [enabled])
  const save = useCallback((next: boolean) => {
    setEnabled(next)
    // 明示設定は端末に保存し、新しいタブで設定等を直接開くときの既定値に使う。
    // 既に開いている別タブにも勝手にマイクを開始させることはしない。
    try { localStorage.setItem(audioPreferenceKey, String(next)) } catch { /* ページ内の設定は反映する。 */ }
  }, [])
  return [enabled, save] as const
}
