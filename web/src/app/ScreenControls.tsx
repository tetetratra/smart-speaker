import React, { useLayoutEffect, useRef } from 'react'
import type { SessionState } from '../features/conversation/sessionReducer'
import type { WakeModeState } from '../features/wakemode/useWakeMode'
import type { ThemeMode } from '../features/theme/useTheme'
import { createSpeakerPanel, speakerPanelState, settingsIcon, homeIcon, type SpeakerPanelState } from '../features/conversation/speakerPanel'
import themeCSS from '../shared/theme.css?inline'
import controlCSS from '../features/conversation/speakerControl.css?inline'
import '../features/conversation/speakerControl.css'
import historyToneCSS from '../features/whiteboard/historyTone.css?inline'
import './ScreenControls.css'

type Props = {
  voice: boolean; mode?: SpeakerPanelState['mode']; session: SessionState; wakeMode: WakeModeState; theme?: ThemeMode
  onHome: () => void; onSettings: () => void; onBrowser?: () => void
}

// アプリ用途では拡張と同じ表示部品、チャット用途では同じ丸いボタンだけを使う。
export function ScreenControls({ voice, mode, session, wakeMode, theme, onHome, onSettings, onBrowser }: Props) {
  const container = useRef<HTMLDivElement>(null)
  const panel = useRef<ReturnType<typeof createSpeakerPanel>>()
  const callbacks = useRef({ onHome, onSettings, onBrowser })
  callbacks.current = { onHome, onSettings, onBrowser }
  const browser = !!onBrowser
  useLayoutEffect(() => {
    if (!voice) return
    const current = createSpeakerPanel(themeCSS + controlCSS, historyToneCSS, () => callbacks.current.onHome(), {
      onBrowser: browser ? () => callbacks.current.onBrowser?.() : undefined,
    })
    current.host.tabIndex = 0
    current.host.dataset.remoteDefault = ''
    container.current?.append(current.host)
    panel.current = current
    return () => { current.dispose(); panel.current = undefined }
  }, [voice, browser])
  useLayoutEffect(() => { const state = speakerPanelState(session, wakeMode.mode, theme ?? 'light'); panel.current?.render(mode ? {...state, mode} : state) }, [session, wakeMode.mode, theme, voice, browser, mode])
  const settings = <button type="button" className="speaker-round-control" aria-label="設定" title="設定" onClick={onSettings}><svg viewBox="0 0 24 24" aria-hidden="true" dangerouslySetInnerHTML={{ __html: settingsIcon }} /></button>
  if (voice) return <><div className="screen-controls">{settings}</div><div className="app-local-speaker-panel" ref={container} /></>
  return <div className="screen-controls">
    {settings}
    <button type="button" className="speaker-round-control" aria-label="ホーム" title="ホーム" onClick={onHome}><svg viewBox="0 0 24 24" aria-hidden="true" dangerouslySetInnerHTML={{ __html: homeIcon }} /></button>
  </div>
}
