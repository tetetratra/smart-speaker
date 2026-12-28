import type { Screen } from '../../app/routes.ts'

// 端末の明示設定と、同じタブの現在の状態を区別して保持する。
export const audioPreferenceKey = 'smart-speaker-audio-enabled'

export function audioPreferenceOnEntry(screen: Screen): boolean | undefined {
  if (screen === 'live') return true
  if (screen === 'chat') return false
}

export function initialAudioPreference(value: string | null, screen: Screen, tabValue: string | null = null): boolean {
  return audioPreferenceOnEntry(screen) ?? ((tabValue ?? value) === 'true')
}
