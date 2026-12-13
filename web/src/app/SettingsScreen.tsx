import React from 'react'
import { PageLayout } from '../shared/ui/PageLayout'
import { WakeModeToggle } from '../features/wakemode/WakeModeToggle'
import type { WakeModeState } from '../features/wakemode/useWakeMode'
import { ThemeToggle } from '../features/theme/ThemeToggle'
import type { ThemeState } from '../features/theme/useTheme'
import { TTSSelect } from '../features/tts/TTSSelect'
import { DisplaySelect } from '../features/display/DisplaySelect'
import type { Display } from '../features/conversation/protocol'
import type { ConnectionStatus, MicStatus, RecognitionStatus } from '../features/conversation/sessionReducer'
import { PlaybackVolumeSlider } from '../plugins/playbackvolume/PlaybackVolumeSlider'
import { MCPServerList } from '../plugins/mcp/MCPServerList'
import type { PlaybackVolumeLevel } from '../plugins/playbackvolume/usePlaybackVolume'
import type { Screen } from './routes'
import './SettingsScreen.css'

const connectionLabels: Record<ConnectionStatus, string> = { offline: 'オフライン', connecting: '接続中', online: 'オンライン' }
const micLabels: Record<MicStatus, string> = { idle: '待機中', detecting: '検出中' }
const recognitionLabels: Record<RecognitionStatus, string> = {
  stopped: '停止中', connecting: '接続中', idle: '待機中', recognizing: '認識中', finalizing: '最終結果待ち', done: '完了', error: 'エラー',
}

// メイン画面からは外した、ふだん触らない設定と状態表示をまとめた画面。
// 状態は会話の状態（sessionReducer）の値で受け取り、日本語の表示名にはここで直す。
export function SettingsScreen(props: {
  connection: ConnectionStatus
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
  navigate: (screen: Screen) => void
}) {
  const { connection, onToggleConnection, mic, recognition, wakeMode, theme, displays, onSelectDisplay, onRenameDisplay, playbackVolumeLevel, onPlaybackVolumeChange, onBack, navigate } = props
  return (
    <PageLayout onBack={onBack}>
      <div className="panel inset settings-panel">
        <SettingsSection title="接続">
          <button onClick={onToggleConnection} className="live-control-btn" aria-label="接続切替" disabled={connection === 'connecting'}>
            <span className={`live-toggle-switch ${connection === 'online' ? 'on' : ''}`}></span>
            接続
          </button>
        </SettingsSection>
        <SettingsSection title="画面を開く">
          <nav className="settings-navigation" aria-label="各画面への移動">
            <button onClick={() => navigate('scenes')} className="live-admin-btn">リモコン</button>
            <button onClick={() => navigate('memory')} className="live-admin-btn">メモリ</button>
            <button onClick={() => navigate('participants')} className="live-admin-btn">会話相手一覧</button>
            <button onClick={() => navigate('actions')} className="live-admin-btn">アクション</button>
            <button onClick={() => navigate('schedules')} className="live-admin-btn">スケジュール</button>
          </nav>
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
