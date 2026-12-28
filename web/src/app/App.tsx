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
import { ChatScreen } from './ChatScreen'
import { BoardHomeScreen } from './BoardHomeScreen'
import { ConversationHistoryScreen } from '../features/conversation/ConversationHistoryScreen'
import type { CameraFacing } from '../features/screencapture/capture'
import { SettingsScreen } from './SettingsScreen'
import { ShellInspectorScreen } from '../plugins/shell/ShellInspectorScreen'
import { useRemoteNavigation } from './useRemoteNavigation'

// App は画面をまたいで生きる状態（音声接続・まどろみ・テーマ・再生音量）を持ち、機能どうしをつなぐ。
// 再生音量を音声接続の音量へ、受信メッセージを各機能へつなぐ。
export function App() {
  const [screen, navigate] = useScreen()
  const [cameraFacing,setCameraFacing] = useState<CameraFacing>('auto')
  const lastAppScreen = useRef<'live' | 'chat'>('live')
  const appScreen = screen === 'live' || screen === 'chat'
  if (screen === 'live' || screen === 'chat') lastAppScreen.current = screen
  // アプリから開いた設定では現在の音声接続を維持し、自端末の選択も可能にする。
  // チャットや他の画面から開いた設定、設定URLの直接表示では音声接続を新たに開始しない。
  const appAudio = useRef(false)
  if (screen === 'live') appAudio.current = true
  else if (screen !== 'settings') appAudio.current = false
  const audioEnabled = screen === 'live' || (screen === 'settings' && appAudio.current)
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
      {/* 最後に開いたアプリ画面は設定を開いている間も維持する。画面切り替え時には同じ状態を使う。 */}
      <div hidden={!appScreen}>
        {lastAppScreen.current === 'chat'
          ? <ChatScreen history={history} navigate={navigate} whiteboard={whiteboard} theme={theme.mode} />
          : <BoardHomeScreen session={voice.state} connect={voice.connect} selectDisplay={voice.selectDisplay} wakeMode={wakeMode} navigate={navigate} whiteboard={whiteboard} widget={widget} theme={theme.mode} />}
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
          captureStatus={voice.captureStatus}
          cameraStatus={voice.cameraStatus}
          cameraFacing={cameraFacing}
          onCameraFacingChange={setCameraFacing}
          onStartCamera={voice.startCamera}
          onStopCamera={voice.stopCamera}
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
          deviceRoutes={voice.state.deviceRoutes}
          deviceSelectionError={voice.state.deviceSelectionError}
          onSelectDevice={(feature, id) => voice.send({type:"select_device",feature,device_id:id})}
          onRenameDisplay={voice.setDisplayName}
          playbackVolumeLevel={playbackVolumeLevel}
          onPlaybackVolumeChange={setPlaybackVolumeLevel}
          onBack={goLive}
        />
      )}
    </PageNavigationContext.Provider>
  )
}
