import React, { useMemo } from 'react'
import { Whiteboard } from '../features/whiteboard/Whiteboard'
import { historyEntries } from '../features/whiteboard/history'
import { SpeechBubble } from '../features/conversation/SpeechBubble'
import { TextMessageForm } from '../features/conversation/TextMessageForm'
import { bubbleOf, splitRecords, type SessionState } from '../features/conversation/sessionReducer'
import type { WakeModeState } from '../features/wakemode/useWakeMode'
import type { Screen } from './routes'
import './LiveScreen.css'

// メイン画面。ホワイトボード・吹き出し・操作ボタン・キャラクターエリアを並べる。
export function LiveScreen(props: {
  session: SessionState
  connect: () => void
  selectDisplay: (name: string) => void
  wakeMode: WakeModeState
  navigate: (screen: Screen) => void
}) {
  const { session, connect, selectDisplay, wakeMode, navigate } = props
  const tools = useMemo(() => historyEntries(splitRecords([...session.records.values()]).others), [session.records])
  const bubble = bubbleOf(session)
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
          <Whiteboard tools={tools} speech={session.speech?.generationId === session.generation ? session.speech : undefined} />
          <SpeechBubble bubble={bubble} speaking={session.speaking && session.mic !== 'detecting'} />
        </div>
        <div className="live-right">
          <div className="live-controls-panel">
            <button onClick={() => navigate('settings')} className={`live-control-btn live-settings-${settingsMode}`} title={settingsMode === 'vad-waiting' ? '発話検知を待機中' : undefined}>設定</button>
            <TextMessageForm />
          </div>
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
  )
}
