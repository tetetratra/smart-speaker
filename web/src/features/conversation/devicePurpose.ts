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
