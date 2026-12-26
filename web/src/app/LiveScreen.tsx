import React, { useMemo } from 'react'
import { settingsMode as getSettingsMode } from '../features/conversation/settingsMode'
import { ConversationHistoryList } from '../features/whiteboard/ConversationHistoryList'
import { userHistoryEntries } from '../features/whiteboard/userHistory'
import { BoardArea } from '../features/whiteboard/Whiteboard'
import type { WhiteboardState } from '../features/whiteboard/useWhiteboard'
import type { ThemeMode } from '../features/theme/useTheme'
import { SpeechBubble } from '../features/conversation/SpeechBubble'
import { TextMessageForm } from '../features/conversation/TextMessageForm'
import { bubbleOf, type SessionState } from '../features/conversation/sessionReducer'
import type { WakeModeState } from '../features/wakemode/useWakeMode'
import type { Screen } from './routes'
import { characterTapActions } from './characterTapActions'
import './LiveScreen.css'

// メイン画面。ホワイトボード・吹き出し・操作ボタン・キャラクターエリアを並べる。
export function LiveScreen(props: {
  session: SessionState
  connect: () => void
  selectDisplay: (name: string) => void
  wakeMode: WakeModeState
  navigate: (screen: Screen) => void
  whiteboard: WhiteboardState
  widget: WhiteboardState
  theme?: ThemeMode
}) {
  const { session, connect, selectDisplay, wakeMode, navigate, whiteboard, widget, theme } = props
  const bubble = bubbleOf(session)
  const userHistory = useMemo(() => userHistoryEntries(session.records.values()), [session.records])
  const settingsMode = getSettingsMode(session, wakeMode.mode)
  const { canWake, canSelect, handleCharacterTap } = characterTapActions(session, connect, selectDisplay, wakeMode)
  return (
    <div className="live-frame" data-app-screen>
      <div className="live-main">
        <div className="live-left">
          <ConversationHistoryList tools={userHistory} pastTools={[]} compact />
          <BoardArea widget={widget} whiteboard={whiteboard} theme={theme} />
          <SpeechBubble bubble={bubble} speaking={session.speaking && session.mic !== 'detecting'} />
        </div>
        <div className="live-right">
          <div className="live-controls-panel">
            <button onClick={() => navigate('settings')} className={`live-control-btn live-settings-${settingsMode}`}>設定</button>
            <TextMessageForm />
          </div>
          <div className="live-character-area">
            <button
              type="button"
              className="live-volume-control"
              data-remote-default
              aria-label="キャラクターエリア"
              disabled={!canWake && !canSelect}
              onClick={handleCharacterTap}
            />
          </div>
        </div>
      </div>
    </div>
  )
}
