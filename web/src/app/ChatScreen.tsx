import React, { useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Whiteboard } from '../features/whiteboard/Whiteboard'
import type { WhiteboardState } from '../features/whiteboard/useWhiteboard'
import type { ThemeMode } from '../features/theme/useTheme'
import type { ActiveConversation } from '../features/conversation/useActiveConversation'
import { TextMessageForm } from '../features/conversation/TextMessageForm'
import { chatRows } from '../features/conversation/chatHistory'
import { entryTone, type HistoryEntry } from '../features/whiteboard/history'
import { apiURL } from '../shared/backend'
import type { Screen } from './routes'
import { bindChatViewport } from './chatViewport'
import '../features/conversation/speakerControl.css'
import './ChatScreen.css'
import { boardSwipeTarget } from './chatBoardSwipe'

const time = new Intl.DateTimeFormat('ja-JP', { hour: '2-digit', minute: '2-digit' })
const day = new Intl.DateTimeFormat('ja-JP', { year: 'numeric', month: 'long', day: 'numeric' })

function HistoryContent({ entry }: { entry: HistoryEntry }) {
  if (entry.kind === 'inbound') return <div className="chat-text">{entry.text}</div>
  if (entry.media.mediaType.startsWith('image/')) return <img className="chat-image" alt="会話に添付した画像" loading="lazy" src={apiURL(`/api/conversation/images/${encodeURIComponent(entry.media.mediaId)}`)} />
  return <div>{entry.title ?? 'メディア'}</div>
}

export function ChatScreen({ history, navigate, whiteboard, theme, brainProcessing }: {
  history: ActiveConversation
  brainProcessing: boolean
  navigate: (screen: Screen) => void; whiteboard: WhiteboardState; theme?: ThemeMode
}) {
  const [boardOpen, setBoardOpen] = useState(false)
  const swipeStart = useRef<{ x: number; y: number }>()
  const swiped = useRef(false)
  const screenRef = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    const screen = screenRef.current
    if (!screen) return
    return bindChatViewport(screen.style, window.visualViewport, window)
  }, [])
  const rows = useMemo(() => chatRows(history.records.values()), [history.records])
  const list = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const follow = useRef(true)
  // 末尾を見ている間だけ着信や画像の描画、入力欄の伸縮に追従する。
  const seek = () => { if (list.current && follow.current) list.current.scrollTop = list.current.scrollHeight }
  useLayoutEffect(() => { seek() }, [rows, boardOpen, brainProcessing])
  useLayoutEffect(() => {
    const observer = new ResizeObserver(seek)
    if (list.current) observer.observe(list.current)
    if (content.current) observer.observe(content.current)
    return () => observer.disconnect()
  }, [])
  return <main className="chat-screen" ref={screenRef} data-app-screen>
    <section className={`chat-board${boardOpen ? ' chat-board-open' : ''}`}
      onTouchStart={event => {
        swiped.current = false
        const touch = event.touches[0]
        swipeStart.current = event.touches.length === 1 ? { x: touch.clientX, y: touch.clientY } : undefined
      }}
      onTouchCancel={() => { swipeStart.current = undefined }}
      onTouchEnd={event => {
        const start = swipeStart.current
        swipeStart.current = undefined
        const touch = event.changedTouches[0]
        if (!start || !touch) return
        const target = boardSwipeTarget(touch.clientX - start.x, touch.clientY - start.y)
        if (target !== undefined) { swiped.current = true; setBoardOpen(target) }
      }}>
      <div className="chat-board-content" id="chat-board" hidden={!boardOpen}>
        <Whiteboard board={whiteboard} theme={theme} label="ホワイトボード" />
      </div>
      <button type="button" className="chat-board-grip" aria-label={boardOpen ? 'ホワイトボードを閉じる' : 'ホワイトボードを開く'} aria-expanded={boardOpen} aria-controls="chat-board"
        onPointerDown={event => { if (event.pointerType !== 'touch') swiped.current = false }}
        onClick={event => { if (!swiped.current || event.detail === 0) setBoardOpen(open => !open); swiped.current = false }}>
        <span aria-hidden="true" />
      </button>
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
        {brainProcessing && <div className="chat-row chat-row-assistant" role="status" aria-label="AIが思考中">
          <div className="chat-bubble chat-thinking" aria-hidden="true"><span>・</span><span>・</span><span>・</span></div>
        </div>}
      </div>
    </div>
    <footer className="chat-composer">
      <div className="chat-controls">
        <button type="button" className="speaker-round-control" aria-label="設定" title="設定" onClick={() => navigate('settings')}><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M10.3 2.5h3.4l.6 2.6 1.5.9 2.5-.8 1.7 2.9-1.9 1.8v1.8l1.9 1.9-1.7 2.9-2.5-.8-1.5.9-.6 2.9h-3.4l-.6-2.9-1.5-.9-2.5.8-1.7-2.9 1.9-1.9V9.9L4 8.1l1.7-2.9 2.5.8 1.5-.9Z" transform="translate(0 1)" /><circle cx="12" cy="12" r="3.2" /></svg></button>
        <span className="speaker-round-control chat-home-control" aria-hidden="true"><svg viewBox="0 0 24 24"><path d="M4 10 12 3l8 7v11H4Z" /></svg></span>
      </div>
      <TextMessageForm />
    </footer>
  </main>
}
