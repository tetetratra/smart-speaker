import type { SessionState } from '../features/conversation/sessionReducer'
import type { WakeModeState } from '../features/wakemode/useWakeMode'

// 旧画面のキャラクター領域と新画面の自端末アイコンが同じ操作を使う。
export function characterTapActions(session: SessionState, connect: () => void, selectDisplay: (name: string) => void, wakeMode: WakeModeState) {
  const connected = session.connection === 'online'
  const offline = session.connection === 'offline'
  const self = session.displays.find(display => display.self)
  const canSelect = connected && self !== undefined && !self.active
  const canWake = offline || (connected && wakeMode.mode?.required === true && !wakeMode.mode.awake)
  const handleCharacterTap = () => {
    if (offline) connect()
    if (canSelect) selectDisplay(self.name)
    if (canWake) void wakeMode.wake()
  }
  return { canSelect, canWake, handleCharacterTap }
}
