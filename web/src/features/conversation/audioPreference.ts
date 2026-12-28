import type { Screen } from '../../app/routes.ts'

// ブラウザプロファイルごとの音声利用設定。アプリ・チャットへの入場時だけ自動変更する。
export const audioPreferenceKey = 'smart-speaker-audio-enabled'

export function audioPreferenceOnEntry(screen: Screen): boolean | undefined {
  if (screen === 'live') return true
  if (screen === 'chat') return false
}

export function initialAudioPreference(value: string | null, screen: Screen): boolean {
  return audioPreferenceOnEntry(screen) ?? (value === 'true')
}
