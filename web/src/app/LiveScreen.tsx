import React, { useMemo, useSyncExternalStore } from 'react'
import { Whiteboard } from '../features/whiteboard/Whiteboard'
import { ConversationHistoryList } from '../features/whiteboard/ConversationHistoryList'
import { userHistoryEntries } from '../features/whiteboard/userHistory'
import type { WhiteboardState } from '../features/whiteboard/useWhiteboard'
import type { ThemeMode } from '../features/theme/useTheme'
import { SpeechBubble } from '../features/conversation/SpeechBubble'
import { TextMessageForm } from '../features/conversation/TextMessageForm'
import { bubbleOf, type SessionState } from '../features/conversation/sessionReducer'
import type { WakeModeState } from '../features/wakemode/useWakeMode'
import type { Screen } from './routes'
import './LiveScreen.css'

// CSSと同じ向きの判定を使い、回転時も吹き出しと履歴を一つずつ配置する。
const portraitQuery = '(orientation: portrait)'
function subscribeOrientation(notify: () => void) {
  const media = window.matchMedia(portraitQuery)
  media.addEventListener('change', notify)
  return () => media.removeEventListener('change', notify)
}
function isPortrait() {
  return window.matchMedia(portraitQuery).matches
}

// メイン画面。ホワイトボード・吹き出し・操作ボタン・キャラクターエリアを並べる。
export function LiveScreen(props: {
  session: SessionState
  connect: () => void
  selectDisplay: (name: string) => void
  wakeMode: WakeModeState
  navigate: (screen: Screen) => void
  whiteboard: WhiteboardState
  theme?: ThemeMode
}) {
  const { session, connect, selectDisplay, wakeMode, navigate, whiteboard, theme } = props
  const portrait = useSyncExternalStore(subscribeOrientation, isPortrait)
  const bubble = bubbleOf(session)
  const userHistory = useMemo(() => userHistoryEntries(session.records.values()), [session.records])
  const speech = <SpeechBubble bubble={bubble} speaking={session.speaking && session.mic !== 'detecting'} />
  const history = <ConversationHistoryList tools={userHistory} pastTools={[]} compact />
  const connected = session.connection === 'online'
  const offline = session.connection === 'offline'
  const self = session.displays.find((display) => display.self)
  const active = connected && self?.active === true
  // 未接続、非選択、会話の受付状態の順で設定ボタンの背景を決める。
  const settingsMode = !connected ? 'off'
    : !active ? 'inactive'
    : !wakeMode.mode?.required ? (wakeMode.mode && session.vadWaiting ? 'vad-waiting' : 'normal')
    : wakeMode.mode.awake ? 'awake' : 'dozing'
  const canSelect = connected && self !== undefined && !self.active
  const canWake = offline || (connected && wakeMode.mode?.required === true && !wakeMode.mode.awake)
  const handleCharacterTap = () => {
    if (offline) connect()
    if (canSelect) selectDisplay(self.name)
    if (canWake) void wakeMode.wake()
  }
  return (
    <div className="live-frame">
      <div className="live-main">
        <div className="live-left">
          <Whiteboard board={whiteboard} theme={theme} />
          {portrait ? speech : history}
        </div>
        <div className="live-right">
          <div className="live-controls-panel">
            <button onClick={() => navigate('settings')} className={`live-control-btn live-settings-${settingsMode}`}>設定</button>
            <TextMessageForm />
          </div>
          <div className="live-character-space">
            <div className="live-character-layout">
              {portrait ? history : speech}
              <div className="live-character-area">
                <button
                  type="button"
                  className="live-volume-control"
                  aria-label="キャラクターエリア"
                  disabled={!canWake && !canSelect}
                  onClick={handleCharacterTap}
                />
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  )
}
