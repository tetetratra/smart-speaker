import React, { useCallback, useEffect, useRef } from 'react'
import { useVoiceSession } from '../features/conversation/useVoiceSession'
import { useWakeMode } from '../features/wakemode/useWakeMode'
import { useMessageListeners } from '../shared/useMessageListeners'
import { useWhiteboard } from '../features/whiteboard/useWhiteboard'
import { useTheme } from '../features/theme/useTheme'
import { PageNavigationContext } from '../shared/ui/PageLayout'
import { UsageScreen } from '../features/aiusage/UsageScreen'
import { MemoryScreen } from '../features/memory/MemoryScreen'
import { ActionScreen } from '../features/actions/ActionScreen'
import { ScheduleScreen } from '../features/schedules/ScheduleScreen'
import { defaultPlaybackVolumeLevel, playbackVolumeGains, usePlaybackVolume } from '../plugins/playbackvolume/usePlaybackVolume'
import { screenFromMessage, useScreen } from './routes'
import { LiveScreen } from './LiveScreen'
import { ConversationHistoryScreen } from '../features/conversation/ConversationHistoryScreen'
import { SettingsScreen } from './SettingsScreen'
import { ShellInspectorScreen } from '../plugins/shell/ShellInspectorScreen'
import { useRemoteNavigation } from './useRemoteNavigation'

// App は画面をまたいで生きる状態（音声接続・まどろみ・テーマ・再生音量）を持ち、機能どうしをつなぐ。
// 再生音量を音声接続の音量へ、受信メッセージを画面の切り替えへつなぐ。
export function App() {
  const [screen, navigate] = useScreen()
  const menuScrollLeft = useRef(0)
  const { listen, receive } = useMessageListeners()
  const onMessage = useCallback((message: unknown) => {
    receive(message)
    const next = screenFromMessage(message)
    if (next) navigate(next)
  }, [receive, navigate])
  const voice = useVoiceSession(playbackVolumeGains[defaultPlaybackVolumeLevel], onMessage)
  const screenConnection = { listen, send: voice.send, connected: voice.state.connection === 'online' }
  const theme = useTheme(screenConnection)
  const whiteboard = useWhiteboard(listen)
  const wakeMode = useWakeMode(screenConnection)
  const [playbackVolumeLevel, setPlaybackVolumeLevel] = usePlaybackVolume(screenConnection)
  const setVolume = voice.setVolume
  useEffect(() => setVolume(playbackVolumeGains[playbackVolumeLevel]), [setVolume, playbackVolumeLevel])
  const goLive = useCallback(() => navigate('live'), [navigate])
  useRemoteNavigation(screen, goLive)
  return (
    <PageNavigationContext.Provider value={{ navigate, menuScrollLeft }}>
      {/* メイン画面は、ホワイトボードのスクロール位置を保つために常にマウントしておき、ほかの画面を開いている間は隠す。 */}
      <div hidden={screen !== 'live'}>
        <LiveScreen session={voice.state} connect={voice.connect} selectDisplay={voice.selectDisplay} wakeMode={wakeMode} navigate={navigate} whiteboard={whiteboard} theme={theme.mode} />
      </div>
      {screen === 'history' && <ConversationHistoryScreen records={voice.state.records} currentConversationStartId={voice.state.currentConversationStartId} connection={voice.state.connection} onBack={goLive} />}
      {screen === 'usage' && <UsageScreen onBack={goLive} />}
      {screen === 'shell' && <ShellInspectorScreen connection={screenConnection} onBack={goLive} />}
      {screen === 'memory' && <MemoryScreen onBack={goLive} />}
      {screen === 'actions' && <ActionScreen onBack={goLive} />}
      {screen === 'schedules' && <ScheduleScreen onBack={goLive} />}
      {screen === 'settings' && (
        <SettingsScreen
          connection={voice.state.connection}
          onToggleConnection={() => {
            if (voice.state.connection === 'online') voice.disconnect()
            else if (voice.state.connection === 'offline') voice.connect()
          }}
          mic={voice.state.mic}
          recognition={voice.state.recognition}
          audioDiagnostics={voice.audioDiagnostics}
          setAudioMode={voice.setAudioMode}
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
