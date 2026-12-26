import type { SessionState } from '../features/conversation/sessionReducer'
import type { WakeModeState } from '../features/wakemode/useWakeMode'

// 音声を担当するWebページだけが、画面のタップで自身を会話端末として選ぶ。
export function characterTapActions(session: SessionState, connect: () => void, selectDisplay: (name: string) => void, wakeMode: WakeModeState) {
  const local = session.audioSource === 'local'
  const connected = local && session.connection === 'online'
  const offline = local && session.connection === 'offline'
  const self = session.displays.find(display => display.self)
  const canSelect = connected && self !== undefined && !self.active
  const canWake = offline || (connected && wakeMode.mode?.required === true && !wakeMode.mode.awake)
  const handleCharacterTap = () => {
    if (!local) return
    if (offline) connect()
    if (canSelect) selectDisplay(self.name)
    if (canWake) void wakeMode.wake()
  }
  return { canSelect, canWake, handleCharacterTap }
}
