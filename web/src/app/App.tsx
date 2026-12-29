import React, { useCallback, useEffect, useMemo, useRef } from 'react'
import { useVoiceSession } from '../features/conversation/useVoiceSession'
import { useDevicePurpose } from '../features/conversation/useDevicePurpose'
import { homeScreen, purposeScreen } from '../features/conversation/devicePurpose'
import { extensionParentOrigin, useExtensionFrame, useExtensionPresentation, frameAction, type ExtensionFrame } from './extensionPresentation'
import { ScreenControls } from './ScreenControls'
import { characterTapActions } from './characterTapActions'
import { useWakeMode } from '../features/wakemode/useWakeMode'
import { useMessageListeners } from '../shared/useMessageListeners'
import { useWhiteboard } from '../features/whiteboard/useWhiteboard'
import { previousBoards } from '../features/whiteboard/boardHistory'
import { useActiveConversation } from '../features/conversation/useActiveConversation'
import { useTheme } from '../features/theme/useTheme'
import { PageNavigationContext } from '../shared/ui/PageLayout'
import { UsageScreen } from '../features/aiusage/UsageScreen'
import { GlobalStateScreen } from '../features/globalstate/GlobalStateScreen'
import { MemoryScreen } from '../features/memory/MemoryScreen'
import { ActionScreen } from '../features/actions/ActionScreen'
import { ScheduleScreen } from '../features/schedules/ScheduleScreen'
import { defaultPlaybackVolumeLevel, playbackVolumeGains, usePlaybackVolume } from '../plugins/playbackvolume/usePlaybackVolume'
import { useScreen } from './routes'
import { ChatScreen } from './ChatScreen'
import { BoardHomeScreen } from './BoardHomeScreen'
import { ConversationHistoryScreen } from '../features/conversation/ConversationHistoryScreen'
import { SettingsScreen } from './SettingsScreen'
import { ShellInspectorScreen } from '../plugins/shell/ShellInspectorScreen'
import { useRemoteNavigation } from './useRemoteNavigation'

// App は画面をまたいで生きる状態（音声接続・まどろみ・テーマ・再生音量）を持ち、機能どうしをつなぐ。
// 再生音量を音声接続の音量へ、受信メッセージを各機能へつなぐ。
export function App() {
  const parentOrigin = extensionParentOrigin()
  const frame = useExtensionFrame(parentOrigin)
  const extensionOwnsPage = useExtensionPresentation()
  if (parentOrigin) return frame ? <SpeakerApp frame={frame} /> : null
  return extensionOwnsPage ? null : <SpeakerApp />
}

function SpeakerApp({ frame }: { frame?: ExtensionFrame }) {
  const [requestedScreen, navigate] = useScreen(!!frame)
  const [savedPurpose, setPurpose] = useDevicePurpose(requestedScreen, !frame)
  const purpose = frame ? 'app' : savedPurpose
  const screen = purposeScreen(requestedScreen, purpose)
  useEffect(() => { if (screen !== requestedScreen) navigate(screen) }, [screen, requestedScreen, navigate])
  useEffect(() => { if (frame) frameAction(frame,'ready') }, [frame?.deviceKey, frame?.parentOrigin])
  const lastAppScreen = useRef<'live' | 'chat'>('live')
  const appScreen = screen === 'live' || screen === 'chat'
  if (screen === 'live' || screen === 'chat') lastAppScreen.current = screen
  const menuScrollLeft = useRef(0)
  const { listen, receive } = useMessageListeners()
  const voice = useVoiceSession(playbackVolumeGains[defaultPlaybackVolumeLevel], receive, purpose === 'app' && !frame, !frame, frame?.deviceKey)
  const screenConnection = { listen, send: voice.send, connected: voice.state.connection === 'online' }
  const theme = useTheme(screenConnection)
  const board = useWhiteboard(listen, 'whiteboard')
  const history = useActiveConversation(voice.state.records, voice.state.currentConversationStartId, voice.state.connection)
  const whiteboard = useMemo(() => ({ ...board, history: previousBoards(history.records.values(), board.blocks) }), [board, history.records])
  const widget = useWhiteboard(listen, 'widget')
  const wakeMode = useWakeMode(screenConnection, purpose === 'app' && !frame)
  const [playbackVolumeLevel, setPlaybackVolumeLevel] = usePlaybackVolume(screenConnection)
  const setVolume = voice.setVolume
  useEffect(() => setVolume(playbackVolumeGains[playbackVolumeLevel]), [setVolume, playbackVolumeLevel])
  const goLive = useCallback(() => navigate(homeScreen(purpose)), [navigate, purpose])
  const { handleCharacterTap } = characterTapActions(voice.state, voice.connect, voice.selectDisplay, wakeMode)
  const home = () => {
    goLive()
    if (frame) frameAction(frame, 'home')
    else if (purpose === 'app') handleCharacterTap()
  }
  const controls = <ScreenControls voice={purpose === 'app'} mode={frame?.mode} session={voice.state} wakeMode={wakeMode} theme={theme.mode}
    onHome={home} onSettings={() => navigate('settings')} onBrowser={frame ? () => frameAction(frame,'browser') : undefined} />
  const onBoardTap = frame ? () => frameAction(frame,'home') : purpose === 'app' && voice.state.audioSource === 'local' ? handleCharacterTap : undefined
  useRemoteNavigation(screen, goLive)
  return (
    <PageNavigationContext.Provider value={{ navigate, menuScrollLeft }}>
      {/* 最後に開いたアプリ画面は設定を開いている間も維持する。画面切り替え時には同じ状態を使う。 */}
      <div hidden={!appScreen}>
        {lastAppScreen.current === 'chat'
          ? <ChatScreen history={history} brainProcessing={voice.state.brainProcessing} controls={controls} whiteboard={whiteboard} theme={theme.mode} />
          : <BoardHomeScreen whiteboard={whiteboard} widget={widget} theme={theme.mode} onBoardTap={onBoardTap} />}
      </div>
      {screen !== 'chat' && controls}
      {screen === 'history' && <ConversationHistoryScreen history={history} onBack={goLive} />}
      {screen === 'usage' && <UsageScreen onBack={goLive} />}
      {screen === 'shell' && <ShellInspectorScreen connection={screenConnection} onBack={goLive} />}
      {screen === 'memory' && <MemoryScreen onBack={goLive} />}
      {screen === 'globalstate' && <GlobalStateScreen onBack={goLive} />}
      {screen === 'actions' && <ActionScreen onBack={goLive} />}
      {screen === 'schedules' && <ScheduleScreen onBack={goLive} />}
      {screen === 'settings' && (
        <SettingsScreen
          connection={voice.state.connection}
          purpose={purpose}
          audioSource={frame ? 'local' : voice.state.audioSource}
          onPurposeChange={frame ? undefined : setPurpose}
          onExtensionSettings={frame ? () => frameAction(frame,'options') : undefined}
          captureStatus={voice.captureStatus}
          cameraStatus={frame?.cameraStatus ?? voice.cameraStatus}
          onStartCamera={voice.startCamera}
          onStopCamera={voice.stopCamera}
          onStartCapture={voice.startCapture}
          onStopCapture={voice.stopCapture}
          extension={voice.extension}
          mic={frame?.mic ?? voice.state.mic}
          recognition={frame?.recognition ?? voice.state.recognition}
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
