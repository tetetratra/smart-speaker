import React from 'react'
import { PageLayout } from '../shared/ui/PageLayout'
import { WakeModeToggle } from '../features/wakemode/WakeModeToggle'
import type { WakeModeState } from '../features/wakemode/useWakeMode'
import { ThemeToggle } from '../features/theme/ThemeToggle'
import type { ThemeState } from '../features/theme/useTheme'
import { TTSSelect } from '../features/tts/TTSSelect'
import { DisplaySelect } from '../features/display/DisplaySelect'
import type { Display, DeviceFeature, DeviceRoutes } from '../features/conversation/protocol'
import type { ConnectionStatus, MicStatus, RecognitionStatus } from '../features/conversation/sessionReducer'
import { PlaybackVolumeSlider } from '../plugins/playbackvolume/PlaybackVolumeSlider'
import { MCPServerList } from '../plugins/mcp/MCPServerList'
import type { PlaybackVolumeLevel } from '../plugins/playbackvolume/usePlaybackVolume'
import { ParticipantList } from '../features/participants/ParticipantList'
import type { AudioSource, ExtensionFeatures } from '../features/conversation/extensionAudio'
import type { CaptureStatus } from '../features/screencapture/capture'
import './SettingsScreen.css'
import type { DevicePurpose } from '../features/conversation/devicePurpose'

const connectionLabels: Record<ConnectionStatus, string> = { offline: 'オフライン', connecting: '接続中', online: 'オンライン' }
const micLabels: Record<MicStatus, string> = { idle: '待機中', detecting: '検出中' }
const recognitionLabels: Record<RecognitionStatus, string> = {
  stopped: '停止中', connecting: '接続中', idle: '待機中', recognizing: '認識中', finalizing: '最終結果待ち', done: '完了', error: 'エラー',
}

// メイン画面からは外した、ふだん触らない設定と状態表示をまとめた画面。
// 状態は会話の状態（sessionReducer）の値で受け取り、日本語の表示名にはここで直す。
export function SettingsScreen(props: {
  connection: ConnectionStatus
  purpose: DevicePurpose
  onPurposeChange?: (purpose: DevicePurpose) => void
  onExtensionSettings?: () => void
  audioSource: AudioSource
  captureStatus: CaptureStatus
  cameraStatus: CaptureStatus
  onStartCamera: () => void
  onStopCamera: () => void
  onStartCapture: () => void
  onStopCapture: () => void
  extension: ExtensionFeatures
  mic: MicStatus
  recognition: RecognitionStatus
  wakeMode: WakeModeState
  theme: ThemeState
  displays: Display[]
  deviceRoutes?: DeviceRoutes
  deviceSelectionError?: string
  onSelectDevice: (feature: DeviceFeature, id: string) => void
  onRenameDisplay: (name: string) => void
  playbackVolumeLevel: PlaybackVolumeLevel
  onPlaybackVolumeChange: (level: PlaybackVolumeLevel) => void
  onBack: () => void
}) {
  const { connection, purpose, onPurposeChange, onExtensionSettings, audioSource, captureStatus, cameraStatus, onStartCamera, onStopCamera, onStartCapture, onStopCapture, extension, mic, recognition, wakeMode, theme, displays, deviceRoutes, deviceSelectionError, onSelectDevice, onRenameDisplay, playbackVolumeLevel, onPlaybackVolumeChange, onBack } = props
  const app = purpose === 'app'
  return (
    <PageLayout onBack={onBack}>
      <div className="panel inset settings-panel">
        <SettingsSection title="端末設定">
          <div className="settings-toggles">
            <div className="device-purpose-row">
              <span className="device-purpose-label">端末用途</span>
              {onPurposeChange ? <div className="device-purpose-control" role="radiogroup" aria-label="端末用途">
                {([['app', 'アプリ'], ['chat', 'チャット']] as const).map(([value, label]) => (
                  <label key={value} className="device-purpose-option">
                    <input type="radio" name="device-purpose" value={value} checked={purpose === value} onChange={() => onPurposeChange(value)} />
                    <span>{label}</span>
                  </label>
                ))}
              </div> : <span className="device-purpose-fixed">アプリ</span>}
            </div>
            {onExtensionSettings && <button type="button" className="live-admin-btn" onClick={onExtensionSettings}>拡張機能の設定</button>}
            {!onExtensionSettings && <div className="settings-toggle-row">
              <button
                className="live-control-btn"
                role="switch"
                aria-label="画面キャプチャを許可"
                aria-checked={captureStatus === 'on'}
                aria-busy={captureStatus === 'starting'}
                disabled={connection !== 'online' || captureStatus === 'unsupported'}
                onClick={captureStatus === 'on' || captureStatus === 'starting' ? onStopCapture : onStartCapture}
              >
                <span className={`live-toggle-switch ${captureStatus === 'on' ? 'on' : ''}`}></span>
                画面キャプチャ
              </button>
              <button className="live-control-btn" role="switch" aria-label="カメラ共有を許可" aria-checked={cameraStatus === 'on' || extension.cameraInUse} aria-busy={cameraStatus === 'starting'}
                disabled={connection !== 'online' || cameraStatus === 'unsupported' || extension.cameraInUse}
                onClick={cameraStatus === 'on' || cameraStatus === 'starting' ? onStopCamera : onStartCamera}>
                <span className={`live-toggle-switch ${cameraStatus === 'on' || extension.cameraInUse ? 'on' : ''}`}></span>
                カメラ{extension.cameraInUse ? '（拡張）' : ''}
              </button>
            </div>}
          </div>
          {captureStatus === 'error' && <div role="alert">画面共有を開始できませんでした。</div>}
          {cameraStatus === 'error' && <div role="alert">カメラ共有を開始できませんでした。</div>}
        </SettingsSection>
        <SettingsSection title="状態">
          <div className="live-status-grid">
            <div className="live-status-card">
              <div className="live-status-label">接続</div>
              <div className="live-status-value">{connectionLabels[connection]}</div>
            </div>
            {app && <>
            <div className="live-status-card">
              <div className="live-status-label">マイク</div>
              <div className="live-status-value">{audioSource === 'local' ? micLabels[mic] : '停止中'}</div>
            </div>
            <div className="live-status-card">
              <div className="live-status-label">認識</div>
              <div className="live-status-value">{audioSource === 'local' ? recognitionLabels[recognition] : '停止中'}</div>
            </div>
            </>}
            <div className="live-status-card">
              <div className="live-status-label">拡張機能</div>
              <div className="live-status-value">{onExtensionSettings || extension.active ? '動作中' : '停止中'}</div>
            </div>
          </div>
        </SettingsSection>
        <SettingsSection title="全体設定">
          <div className="settings-toggle-row">
            {app && <WakeModeToggle state={wakeMode} />}
            <ThemeToggle state={theme} />
          </div>
        </SettingsSection>
        <SettingsSection title="機能ごとの端末">
          <DisplaySelect displays={displays} routes={deviceRoutes} error={deviceSelectionError} onSelect={onSelectDevice} onRename={onRenameDisplay} />
        </SettingsSection>
        {app && <>
        <SettingsSection title="読み上げ音声">
          <TTSSelect />
        </SettingsSection>
        <SettingsSection title="再生音量">
          <PlaybackVolumeSlider level={playbackVolumeLevel} onChange={onPlaybackVolumeChange} />
        </SettingsSection>
        </>}
        <SettingsSection title="会話相手一覧">
          <ParticipantList />
        </SettingsSection>
        <SettingsSection title="MCPサーバー">
          <MCPServerList />
        </SettingsSection>
      </div>
    </PageLayout>
  )
}

function SettingsSection({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="settings-section">
      <h2 className="settings-section-title">{title}</h2>
      {children}
    </section>
  )
}
