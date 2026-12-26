import React, { useLayoutEffect, useRef } from 'react'
import { BoardArea } from '../features/whiteboard/Whiteboard'
import type { WhiteboardState } from '../features/whiteboard/useWhiteboard'
import type { ThemeMode } from '../features/theme/useTheme'
import type { SessionState } from '../features/conversation/sessionReducer'
import type { WakeModeState } from '../features/wakemode/useWakeMode'
import { createSpeakerPanel, speakerPanelState } from '../features/conversation/speakerPanel'
import themeCSS from '../shared/theme.css?inline'
import speakerControlCSS from '../features/conversation/speakerControl.css?inline'
import '../features/conversation/speakerControl.css'
import historyToneCSS from '../features/whiteboard/historyTone.css?inline'
import type { Screen } from './routes'
import { characterTapActions } from './characterTapActions'
import './BoardHomeScreen.css'

type Props = {
  session: SessionState
  connect: () => void
  selectDisplay: (name: string) => void
  wakeMode: WakeModeState
  navigate: (screen: Screen) => void
  whiteboard: WhiteboardState
  widget: WhiteboardState
  theme?: ThemeMode
}

function LocalSpeakerPanel({ session, wakeMode, theme, onHome }: { session: SessionState; wakeMode: WakeModeState; theme?: ThemeMode; onHome: () => void }) {
  const container = useRef<HTMLDivElement>(null)
  const panel = useRef<ReturnType<typeof createSpeakerPanel>>()
  const onHomeRef = useRef(onHome)
  onHomeRef.current = onHome
  // StrictModeでも毎回新しいホストを作り、アンマウントで取り除く。
  useLayoutEffect(() => {
    const current = createSpeakerPanel(themeCSS + speakerControlCSS, historyToneCSS, () => onHomeRef.current())
    current.host.tabIndex = 0
    current.host.dataset.remoteDefault = ''
    container.current?.append(current.host)
    panel.current = current
    return () => { current.dispose(); panel.current = undefined }
  }, [])
  useLayoutEffect(() => panel.current?.render(speakerPanelState(session, wakeMode.mode, theme ?? 'light')), [session, wakeMode.mode, theme])
  return <div className="app-local-speaker-panel" ref={container} />
}

// ホワイトボード/ウィジェットを全面に配置し、設定と自端末の音声パネルだけを重ねる。
export function BoardHomeScreen({ session, connect, selectDisplay, wakeMode, navigate, whiteboard, widget, theme }: Props) {
  const { handleCharacterTap } = characterTapActions(session, connect, selectDisplay, wakeMode)
  return (
    <main className="board-home-screen" data-app-screen>
      <BoardArea widget={widget} whiteboard={whiteboard} theme={theme}
        onBoardTap={session.audioSource === 'local' ? handleCharacterTap : undefined} />
      <button type="button" className="speaker-round-control board-home-settings" aria-label="設定画面" title="設定画面" onClick={() => navigate('settings')}>
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M10.3 2.5h3.4l.6 2.6 1.5.9 2.5-.8 1.7 2.9-1.9 1.8v1.8l1.9 1.9-1.7 2.9-2.5-.8-1.5.9-.6 2.9h-3.4l-.6-2.9-1.5-.9-2.5.8-1.7-2.9 1.9-1.9V9.9L4 8.1l1.7-2.9 2.5.8 1.5-.9Z" transform="translate(0 1)" />
          <circle cx="12" cy="12" r="3.2" />
        </svg>
      </button>
      {session.audioSource === 'local' &&
        <LocalSpeakerPanel session={session} wakeMode={wakeMode} theme={theme} onHome={handleCharacterTap} />}
    </main>
  )
}
