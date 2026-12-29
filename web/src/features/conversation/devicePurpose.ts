import type { Screen } from '../../app/routes.ts'

export type DevicePurpose = 'app' | 'chat'
export const devicePurposeKey = 'smart-speaker-device-purpose'
export const audioPreferenceKey = 'smart-speaker-audio-enabled'

export function initialDevicePurpose(value: string | null, screen: Screen, legacyValue: string | null = null): DevicePurpose {
  if (value === 'app' || value === 'chat') return value
  if (screen === 'chat') return 'chat'
  if (screen === 'live') return 'app'
  return legacyValue === 'false' ? 'chat' : 'app'
}

export function homeScreen(purpose: DevicePurpose): Screen {
  return purpose === 'app' ? 'live' : 'chat'
}

export function purposeScreen(screen: Screen, purpose: DevicePurpose): Screen {
  return screen === 'live' || screen === 'chat' ? homeScreen(purpose) : screen
}

// 明示した端末用途は同じオリジンの全タブで共有する。画面を移動するだけでは保存しない。
export function isDevicePurpose(value: unknown): value is DevicePurpose {
  return value === 'app' || value === 'chat'
}

export function subscribeDevicePurpose(
  storage: Pick<Storage, 'getItem'>,
  events: Pick<Window, 'addEventListener' | 'removeEventListener'>,
  onChange: (purpose: DevicePurpose) => void,
): () => void {
  const read = () => {
    try {
      // 遅れて届いた通知が古い値を戻さないよう、通知時点の正本を読む。
      const purpose = storage.getItem(devicePurposeKey)
      if (isDevicePurpose(purpose)) onChange(purpose)
    } catch { /* 保存領域が使えない場合は現在のページだけ。 */ }
  }
  const changed = (event: StorageEvent) => {
    if (event.key === devicePurposeKey && event.storageArea === storage) read()
  }
  events.addEventListener('storage', changed)
  read()
  return () => events.removeEventListener('storage', changed)
}
