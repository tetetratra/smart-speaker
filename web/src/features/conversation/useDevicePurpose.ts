import { useCallback, useLayoutEffect, useState } from 'react'
import { audioPreferenceKey, devicePurposeKey, initialDevicePurpose, type DevicePurpose } from './devicePurpose'
import type { Screen } from '../../app/routes'

export function useDevicePurpose(screen: Screen, persist = true) {
  const [purpose, setPurpose] = useState(() => {
    try { return initialDevicePurpose(localStorage.getItem(devicePurposeKey), screen, localStorage.getItem(audioPreferenceKey)) }
    catch { return initialDevicePurpose(null, screen) }
  })
  useLayoutEffect(() => {
    if (!persist) return
    try { localStorage.setItem(devicePurposeKey, purpose) } catch { /* 保存できなければ現在のページだけ。 */ }
  }, [purpose, persist])
  const save = useCallback((next: DevicePurpose) => setPurpose(next), [])
  return [purpose, save] as const
}
