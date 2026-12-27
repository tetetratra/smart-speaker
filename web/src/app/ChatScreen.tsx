import React, { useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Whiteboard } from '../features/whiteboard/Whiteboard'
import type { WhiteboardState } from '../features/whiteboard/useWhiteboard'
import type { ThemeMode } from '../features/theme/useTheme'
import type { ActiveConversation } from '../features/conversation/useActiveConversation'
import type { SessionState } from '../features/conversation/sessionReducer'
import { TextMessageForm } from '../features/conversation/TextMessageForm'
import { chatRows } from '../features/conversation/chatHistory'
import { entryTone, type HistoryEntry } from '../features/whiteboard/history'
import { apiURL } from '../shared/backend'
import type { Screen } from './routes'
import './ChatScreen.css'

const time = new Intl.DateTimeFormat('ja-JP', { hour: '2-digit', minute: '2-digit' })
const day = new Intl.DateTimeFormat('ja-JP', { year: 'numeric', month: 'long', day: 'numeric' })

function HistoryContent({ entry }: { entry: HistoryEntry }) {
  if (entry.kind === 'inbound') return <div className="chat-text">{entry.text}</div>
  if (entry.media.mediaType.startsWith('image/')) return <img className="chat-image" alt="会話に添付した画像" loading="lazy" src={apiURL(`/api/conversation/images/${encodeURIComponent(entry.media.mediaId)}`)} />
  return <div>{entry.title ?? 'メディア'}</div>
}

function Icon({ children }: { children: React.ReactNode }) {
  return <svg viewBox="0 0 24 24" width="22" height="22" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{children}</svg>
}

export function ChatScreen({ history, session, micEnabled, onToggleMic, navigate, whiteboard, theme }: {
  history: ActiveConversation; session: SessionState; micEnabled: boolean; onToggleMic: () => void
  navigate: (screen: Screen) => void; whiteboard: WhiteboardState; theme?: ThemeMode
}) {
  const [boardOpen, setBoardOpen] = useState(true)
  const screenRef = useRef<HTMLElement>(null)
  // iOSではキーボードが開いてもレイアウト用viewportが縮まらない場合がある。
  // 実際に見える高さを使い、入力欄がキーボードの下へ隠れないようにする。
  useLayoutEffect(() => {
    const viewport = window.visualViewport
    const resize = () => {
      if (!viewport || viewport.scale !== 1) {
        screenRef.current?.style.removeProperty('--chat-visible-height')
        return
      }
      screenRef.current?.style.setProperty('--chat-visible-height', `${viewport.height}px`)
    }
    resize()
    viewport?.addEventListener('resize', resize)
    return () => viewport?.removeEventListener('resize', resize)
  }, [])
  const rows = useMemo(() => chatRows(history.records.values()), [history.records])
  const list = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const follow = useRef(true)
  // 末尾を見ている間だけ着信や画像の描画、入力欄の伸縮に追従する。
  const seek = () => { if (list.current && follow.current) list.current.scrollTop = list.current.scrollHeight }
  useLayoutEffect(() => { seek() }, [rows, boardOpen])
  useLayoutEffect(() => {
    const observer = new ResizeObserver(seek)
    if (list.current) observer.observe(list.current)
    if (content.current) observer.observe(content.current)
    return () => observer.disconnect()
  }, [])
  const micStatus = micEnabled
    ? session.audioSource === 'extension' ? 'Chrome拡張が音声を担当中'
      : session.audioConnection === 'failed' ? '音声接続に失敗（停止）' : '音声を停止'
    : '音声を開始'
  return <main className="chat-screen" ref={screenRef} data-app-screen>
    <header className="chat-topbar">
      <button type="button" aria-label="設定画面" onClick={() => navigate('settings')}><Icon><path d="M10.3 2.5h3.4l.6 2.6 1.5.9 2.5-.8 1.7 2.9-1.9 1.8v1.8l1.9 1.9-1.7 2.9-2.5-.8-1.5.9-.6 2.9h-3.4l-.6-2.9-1.5-.9-2.5.8-1.7-2.9 1.9-1.9V9.9L4 8.1l1.7-2.9 2.5.8 1.5-.9Z" transform="translate(0 1)" /><circle cx="12" cy="12" r="3.2" /></Icon></button>
      <button type="button" aria-label={boardOpen ? 'ホワイトボードを閉じる' : 'ホワイトボードを開く'} aria-expanded={boardOpen} aria-controls="chat-board" onClick={() => setBoardOpen(open => !open)}>
        <Icon><rect x="3" y="4" width="18" height="14" rx="2" /><path d="M8 21h8m-4-3v3M7 9h10m-10 4h6" /></Icon>
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="1.7" aria-hidden="true"><path d={boardOpen ? 'm3 10 5-5 5 5' : 'm3 6 5 5 5-5'} /></svg>
      </button>
    </header>
    <section className="chat-board" id="chat-board" hidden={!boardOpen}>
      <Whiteboard board={whiteboard} theme={theme} label="ホワイトボード" />
    </section>
    <div className="chat-history" ref={list} aria-label="チャット履歴" tabIndex={0} data-remote-scroll onScroll={() => {
      const el = list.current
      if (el) follow.current = el.scrollHeight - el.clientHeight - el.scrollTop < 32
    }}>
      <div className="chat-history-content" ref={content}>
        {history.error && <div className="error-banner" role="alert">{history.error}</div>}
        {history.loading && rows.length === 0 && <div className="chat-day">読み込み中…</div>}
        {rows.map((row, index) => {
          const date = new Date(row.timestamp)
          const valid = Number.isFinite(row.timestamp)
          const dateLabel = valid ? day.format(date) : ''
          const before = rows[index - 1]?.timestamp
          const dayChanged = valid && (!Number.isFinite(before) || dateLabel !== day.format(new Date(before)))
          const timeLabel = valid ? time.format(date) : ''
          const entry = row.entries[0]
          return <React.Fragment key={row.id}>
            {dayChanged && <div className="chat-day">{dateLabel === day.format(new Date()) ? '今日' : dateLabel}</div>}
            {row.side === 'event' ? <details className="chat-event" onToggle={event => { if (event.currentTarget.open) follow.current = false }}>
              <summary className={`live-tool-toast ${entryTone(entry)}`}><span>{entry.title}</span><time>{timeLabel}</time><span aria-hidden="true">›</span></summary>
              <div className="chat-event-body"><HistoryContent entry={entry} />{entry.error && <p>{entry.error}</p>}</div>
            </details> : <div className={`chat-row chat-row-${row.side}`}>
              <div className="chat-bubble">{row.entries.map(item => <HistoryContent key={item.id} entry={item} />)}</div>
              <time dateTime={valid ? date.toISOString() : undefined}>{timeLabel}</time>
            </div>}
          </React.Fragment>
        })}
      </div>
    </div>
    <footer className="chat-composer">
      <TextMessageForm multiline micButton={<button type="button" className="chat-mic" aria-label={micStatus} title={micStatus} aria-pressed={micEnabled} onClick={onToggleMic}>
        <Icon><rect x="9" y="3" width="6" height="12" rx="3" /><path d="M5 11a7 7 0 0 0 14 0m-7 7v3m-3 0h6" />{(!micEnabled || session.audioSource !== 'local') && <path d="m3 3 18 18" />}</Icon>
      </button>} />
    </footer>
  </main>
}
