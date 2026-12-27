import React from 'react'
import { PageLayout } from '../shared/ui/PageLayout'
import { WakeModeToggle } from '../features/wakemode/WakeModeToggle'
import type { WakeModeState } from '../features/wakemode/useWakeMode'
import { ThemeToggle } from '../features/theme/ThemeToggle'
import type { ThemeState } from '../features/theme/useTheme'
import { TTSSelect } from '../features/tts/TTSSelect'
import { DisplaySelect } from '../features/display/DisplaySelect'
import type { Display } from '../features/conversation/protocol'
import type { AudioConnectionStatus, ConnectionStatus, MicStatus, RecognitionStatus } from '../features/conversation/sessionReducer'
import { PlaybackVolumeSlider } from '../plugins/playbackvolume/PlaybackVolumeSlider'
import { MCPServerList } from '../plugins/mcp/MCPServerList'
import type { PlaybackVolumeLevel } from '../plugins/playbackvolume/usePlaybackVolume'
import type { AudioSource } from '../features/conversation/extensionAudio'
import { ParticipantList } from '../features/participants/ParticipantList'
import type { CaptureStatus } from '../features/screencapture/capture'
import './SettingsScreen.css'

const connectionLabels: Record<ConnectionStatus, string> = { offline: 'オフライン', connecting: '接続中', online: 'オンライン' }
function audioConnectionLabel(connection: ConnectionStatus, source: AudioSource, audio: AudioConnectionStatus, displays: Display[]) {
  if (connection === 'offline') return '未接続'
  if (source === 'disabled') return '表示専用（音声オフ）'
  if (source === 'extension') return '表示専用（Chrome拡張へ委譲）'
  if (source === 'checking') return 'Chrome拡張の接続を確認中'
  if (audio === 'online') {
    const active = displays.find(display => display.active)
    return active?.self ? '接続済み（この端末が担当）' : active ? '接続済み（他端末が担当）' : '接続済み（担当端末確認中）'
  }
  if (audio === 'failed') return '接続できませんでした'
  return audio === 'connecting' ? '接続中' : '未接続'
}
const micLabels: Record<MicStatus, string> = { idle: '待機中', detecting: '検出中' }
const recognitionLabels: Record<RecognitionStatus, string> = {
  stopped: '停止中', connecting: '接続中', idle: '待機中', recognizing: '認識中', finalizing: '最終結果待ち', done: '完了', error: 'エラー',
}

// メイン画面からは外した、ふだん触らない設定と状態表示をまとめた画面。
// 状態は会話の状態（sessionReducer）の値で受け取り、日本語の表示名にはここで直す。
export function SettingsScreen(props: {
  connection: ConnectionStatus
  audioConnection: AudioConnectionStatus
  audioSource: AudioSource
  captureStatus: CaptureStatus
  onStartCapture: () => void
  onStopCapture: () => void
  onToggleConnection: () => void
  mic: MicStatus
  recognition: RecognitionStatus
  wakeMode: WakeModeState
  theme: ThemeState
  displays: Display[]
  onSelectDisplay: (name: string) => void
  onRenameDisplay: (name: string) => void
  playbackVolumeLevel: PlaybackVolumeLevel
  onPlaybackVolumeChange: (level: PlaybackVolumeLevel) => void
  onBack: () => void
}) {
  const { connection, audioConnection, audioSource, captureStatus, onStartCapture, onStopCapture, onToggleConnection, mic, recognition, wakeMode, theme, displays, onSelectDisplay, onRenameDisplay, playbackVolumeLevel, onPlaybackVolumeChange, onBack } = props
  return (
    <PageLayout onBack={onBack}>
      <div className="panel inset settings-panel">
        <SettingsSection title="接続">
          <button onClick={onToggleConnection} className="live-control-btn" aria-label="接続切替" disabled={connection === 'connecting'}>
            <span className={`live-toggle-switch ${connection === 'online' ? 'on' : ''}`}></span>
            接続
          </button>
          <div className="settings-audio-connection" role="status">
            音声：{audioConnectionLabel(connection, audioSource, audioConnection, displays)}
          </div>
        </SettingsSection>
        <SettingsSection title="画面キャプチャ">
          {captureStatus === 'unsupported' ? <div role="status">画面共有に対応したSafariで利用できます。</div> : <>
            <button
              className="live-control-btn"
              aria-label="画面キャプチャを許可"
              aria-pressed={captureStatus === 'on'}
              disabled={connection !== 'online'}
              onClick={captureStatus === 'on' || captureStatus === 'starting' ? onStopCapture : onStartCapture}
            >
              <span className={`live-toggle-switch ${captureStatus === 'on' ? 'on' : ''}`}></span>
              {captureStatus === 'on' ? '共有中（停止する）' : captureStatus === 'starting' ? '許可を待っています（取り消す）' : '画面キャプチャを許可する'}
            </button>
            <div className="settings-audio-connection" role="status">
              {captureStatus === 'error' ? '画面共有を開始できませんでした。' : captureStatus === 'on' ? 'AIが画面について尋ねられたときにだけ静止画を取得できます。' : '共有していません。再読み込みや切断後は再度許可してください。'}
            </div>
          </>}
        </SettingsSection>
        <SettingsSection title="状態">
          <div className="live-status-grid">
            <div className="live-status-card">
              <div className="live-status-label">接続</div>
              <div className="live-status-value">{connectionLabels[connection]}</div>
            </div>
            <div className="live-status-card">
              <div className="live-status-label">マイク</div>
              <div className="live-status-value">{micLabels[mic]}</div>
            </div>
            <div className="live-status-card">
              <div className="live-status-label">認識</div>
              <div className="live-status-value">{recognitionLabels[recognition]}</div>
            </div>
          </div>
        </SettingsSection>
        <SettingsSection title="会話する端末">
          <DisplaySelect displays={displays} onSelect={onSelectDisplay} onRename={onRenameDisplay} />
        </SettingsSection>
        <SettingsSection title="まどろみ">
          <div className="settings-toggle">
            <WakeModeToggle state={wakeMode} />
          </div>
        </SettingsSection>
        <SettingsSection title="テーマ">
          <div className="settings-toggle">
            <ThemeToggle state={theme} />
          </div>
        </SettingsSection>
        <SettingsSection title="読み上げ音声">
          <TTSSelect />
        </SettingsSection>
        <SettingsSection title="再生音量">
          <PlaybackVolumeSlider level={playbackVolumeLevel} onChange={onPlaybackVolumeChange} />
        </SettingsSection>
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
