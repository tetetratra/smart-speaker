import type { SessionState } from './sessionReducer.ts'

// 通常画面と拡張のホームボタンで、接続・選択端末・受付状態を同じ色にする。
export function settingsMode(session: SessionState, wake?: { required: boolean; awake: boolean }) {
  if (session.connection !== 'online') return 'off'
  if (!session.displays.some(display => display.self && display.active)) return 'inactive'
  if (!wake?.required) return wake && session.vadWaiting ? 'vad-waiting' : 'normal'
  return wake.awake ? 'awake' : 'dozing'
}
