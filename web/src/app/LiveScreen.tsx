import React, { useMemo } from 'react'
import { Whiteboard } from '../features/whiteboard/Whiteboard'
import { historyEntries } from '../features/whiteboard/history'
import { SpeechBubble } from '../features/conversation/SpeechBubble'
import { bubbleOf, type SessionState } from '../features/conversation/sessionReducer'
import type { WakeModeState } from '../features/wakemode/useWakeMode'
import type { Screen } from './routes'
import './LiveScreen.css'

// メイン画面。ホワイトボード・吹き出し・操作ボタン・キャラクターエリアを並べる。
export function LiveScreen(props: {
  session: SessionState
  connect: () => void
  disconnect: () => void
  selectDisplay: (name: string) => void
  wakeMode: WakeModeState
  navigate: (screen: Screen) => void
}) {
  const { session, connect, disconnect, selectDisplay, wakeMode, navigate } = props
  const tools = useMemo(() => historyEntries(session.records.values()), [session.records])
  const bubble = bubbleOf(session)
  const connected = session.connection === 'online'
  // 接続を試みている間に押しても、確立途中の接続を捨ててやり直さないよう、何もしない。
  const offline = session.connection === 'offline'
  const toggleConnection = () => {
    if (connected) disconnect()
    else if (offline) connect()
  }
  // 電源OFFを優先し、モードを取得できない間は従来どおり通常表示にする。
  const characterMode = !connected ? 'off'
    : !wakeMode.mode?.required ? 'normal'
    : wakeMode.mode.awake ? 'awake' : 'dozing'
  const canWake = characterMode === 'off' || characterMode === 'dozing'
  const self = session.displays.find((display) => display.self)
  const active = connected && self?.active === true
  const canSelect = connected && self !== undefined && !self.active
  // 電源OFF時もタップで接続し、半覚醒にする。音声接続と状態更新は独立している。
  const handleCharacterTap = () => {
    if (canSelect) selectDisplay(self.name)
    if (!canWake) return
    if (offline) connect()
    void wakeMode.wake()
  }
  return (
    <div className="live-frame">
      <div className="live-main">
        <div className="live-left">
          <Whiteboard tools={tools} speech={session.speech?.generationId === session.generation ? session.speech : undefined} />
          <SpeechBubble bubble={bubble} speaking={session.speaking} />
        </div>
        <div className="live-right">
          <div className="live-controls-panel">
            {/* 接続切替と設定への入口を並べる。 */}
            <div className="live-controls-toggles">
              <button onClick={toggleConnection} className="live-control-btn" aria-label="接続切替">
                <span className={`live-toggle-switch ${connected ? 'on' : ''}`}></span>
                接続
              </button>
              <button onClick={() => navigate('settings')} className="live-control-btn">設定</button>
            </div>
          </div>
          <div className="live-character-area">
            <button
              type="button"
              className={`live-volume-control live-character-${characterMode}${active ? ' live-character-active' : ''}`}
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
