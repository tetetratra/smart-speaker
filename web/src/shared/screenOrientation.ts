// 表示の向きはブラウザだけの設定。端末を物理的に回転させたり、サーバーへ送ったりしない。
export type ScreenOrientation = 'portrait' | 'landscape'
export type OrientationPreference = 'auto' | ScreenOrientation

export const orientationStorageKey = 'smart-speaker.screen-orientation'

export function parseOrientationPreference(value: string | null): OrientationPreference {
  return value === 'portrait' || value === 'landscape' ? value : 'auto'
}

export function effectiveOrientation(preference: OrientationPreference, devicePortrait: boolean): ScreenOrientation {
  return preference === 'auto' ? (devicePortrait ? 'portrait' : 'landscape') : preference
}
