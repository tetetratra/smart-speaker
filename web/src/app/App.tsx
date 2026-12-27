import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useVoiceSession } from '../features/conversation/useVoiceSession'
import { useWakeMode } from '../features/wakemode/useWakeMode'
import { useMessageListeners } from '../shared/useMessageListeners'
import { useWhiteboard } from '../features/whiteboard/useWhiteboard'
import { previousBoards } from '../features/whiteboard/boardHistory'
import { useActiveConversation } from '../features/conversation/useActiveConversation'
import { useTheme } from '../features/theme/useTheme'
import { PageNavigationContext } from '../shared/ui/PageLayout'
import { UsageScreen } from '../features/aiusage/UsageScreen'
import { MemoryScreen } from '../features/memory/MemoryScreen'
import { ActionScreen } from '../features/actions/ActionScreen'
import { ScheduleScreen } from '../features/schedules/ScheduleScreen'
import { defaultPlaybackVolumeLevel, playbackVolumeGains, usePlaybackVolume } from '../plugins/playbackvolume/usePlaybackVolume'
import { useScreen } from './routes'
import { LiveScreen } from './LiveScreen'
import { ChatScreen } from './ChatScreen'
import { BoardHomeScreen } from './BoardHomeScreen'
import { ConversationHistoryScreen } from '../features/conversation/ConversationHistoryScreen'
import { SettingsScreen } from './SettingsScreen'
import { ShellInspectorScreen } from '../plugins/shell/ShellInspectorScreen'
import { useRemoteNavigation } from './useRemoteNavigation'

// App は画面をまたいで生きる状態（音声接続・まどろみ・テーマ・再生音量）を持ち、機能どうしをつなぐ。
// 再生音量を音声接続の音量へ、受信メッセージを各機能へつなぐ。
export function App() {
  const [screen, navigate] = useScreen()
  const lastAppScreen = useRef<'live' | 'legacy' | 'chat'>('live')
  const appScreen = screen === 'live' || screen === 'legacy' || screen === 'chat'
  if (screen === 'live' || screen === 'legacy' || screen === 'chat') lastAppScreen.current = screen
  const [chatMic, setChatMic] = useState(false)
  useEffect(() => { if (screen !== 'chat') setChatMic(false) }, [screen])
  const audioEnabled = lastAppScreen.current !== 'chat' || (screen === 'chat' && chatMic)
  const menuScrollLeft = useRef(0)
  const { listen, receive } = useMessageListeners()
  const voice = useVoiceSession(playbackVolumeGains[defaultPlaybackVolumeLevel], receive, audioEnabled)
  const screenConnection = { listen, send: voice.send, connected: voice.state.connection === 'online' }
  const theme = useTheme(screenConnection)
  const board = useWhiteboard(listen, 'whiteboard')
  const history = useActiveConversation(voice.state.records, voice.state.currentConversationStartId, voice.state.connection)
  const whiteboard = useMemo(() => ({ ...board, history: previousBoards(history.records.values(), board.blocks) }), [board, history.records])
  const widget = useWhiteboard(listen, 'widget')
  const wakeMode = useWakeMode(screenConnection)
  const [playbackVolumeLevel, setPlaybackVolumeLevel] = usePlaybackVolume(screenConnection)
  const setVolume = voice.setVolume
  useEffect(() => setVolume(playbackVolumeGains[playbackVolumeLevel]), [setVolume, playbackVolumeLevel])
  const goLive = useCallback(() => navigate('live'), [navigate])
  useRemoteNavigation(screen, goLive)
  return (
    <PageNavigationContext.Provider value={{ navigate, menuScrollLeft }}>
      {/* 最後に開いたアプリ画面は設定を開いている間も維持する。新旧切り替え時には同じ状態を使う。 */}
      <div hidden={!appScreen}>
        {lastAppScreen.current === 'chat'
          ? <ChatScreen history={history} session={voice.state} micEnabled={chatMic} onToggleMic={() => setChatMic(value => !value)} navigate={navigate} whiteboard={whiteboard} theme={theme.mode} />
          : lastAppScreen.current === 'live'
          ? <BoardHomeScreen session={voice.state} connect={voice.connect} selectDisplay={voice.selectDisplay} wakeMode={wakeMode} navigate={navigate} whiteboard={whiteboard} widget={widget} theme={theme.mode} />
          : <LiveScreen session={voice.state} connect={voice.connect} selectDisplay={voice.selectDisplay} wakeMode={wakeMode} navigate={navigate} whiteboard={whiteboard} widget={widget} theme={theme.mode} />}
      </div>
      {screen === 'history' && <ConversationHistoryScreen history={history} onBack={goLive} />}
      {screen === 'usage' && <UsageScreen onBack={goLive} />}
      {screen === 'shell' && <ShellInspectorScreen connection={screenConnection} onBack={goLive} />}
      {screen === 'memory' && <MemoryScreen onBack={goLive} />}
      {screen === 'actions' && <ActionScreen onBack={goLive} />}
      {screen === 'schedules' && <ScheduleScreen onBack={goLive} />}
      {screen === 'settings' && (
        <SettingsScreen
          connection={voice.state.connection}
          audioConnection={voice.state.audioConnection}
          audioSource={voice.state.audioSource}
          captureStatus={voice.captureStatus}
          onStartCapture={voice.startCapture}
          onStopCapture={voice.stopCapture}
          onToggleConnection={() => {
            if (voice.state.connection === 'online') voice.disconnect()
            else if (voice.state.connection === 'offline') voice.connect()
          }}
          mic={voice.state.mic}
          recognition={voice.state.recognition}
          wakeMode={wakeMode}
          theme={theme}
          displays={voice.state.displays}
          onSelectDisplay={voice.selectDisplay}
          onRenameDisplay={voice.setDisplayName}
          playbackVolumeLevel={playbackVolumeLevel}
          onPlaybackVolumeChange={setPlaybackVolumeLevel}
          onBack={goLive}
        />
      )}
    </PageNavigationContext.Provider>
  )
}
