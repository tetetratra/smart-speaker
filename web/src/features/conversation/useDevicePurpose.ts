import { useCallback, useLayoutEffect, useState } from 'react'
import { audioPreferenceKey, devicePurposeKey, initialDevicePurpose, isDevicePurpose, subscribeDevicePurpose, type DevicePurpose } from './devicePurpose'
import type { Screen } from '../../app/routes'

export function useDevicePurpose(screen: Screen, persist = true) {
  const [purpose, setPurpose] = useState(() => {
    try { return initialDevicePurpose(localStorage.getItem(devicePurposeKey), screen, localStorage.getItem(audioPreferenceKey)) }
    catch { return initialDevicePurpose(null, screen) }
  })
  useLayoutEffect(() => {
    if (!persist) return
    try {
      // 初回にだけ既定値を保存する。別のタブから受け取った値を書き戻さない。
      if (!isDevicePurpose(localStorage.getItem(devicePurposeKey))) localStorage.setItem(devicePurposeKey, purpose)
      return subscribeDevicePurpose(localStorage, window, setPurpose)
    } catch { /* 保存できなければ現在のページだけ。 */ }
  }, [persist])
  const save = useCallback((next: DevicePurpose) => {
    if (persist) {
      try { localStorage.setItem(devicePurposeKey, next) } catch { /* 現在のページには反映する。 */ }
    }
    setPurpose(next)
  }, [persist])
  return [purpose, save] as const
}
