import React, { useEffect, useMemo, useRef } from 'react'
import { createWhiteboardAutoScroll, WHITEBOARD_FIXED_SPEED, type WhiteboardAutoScroll } from './autoScroll'
import { conversationEvents, entryTone, type HistoryEntry } from './history'
import { apiURL } from '../../shared/backend'
import { RoutingMarks } from './RoutingMarks'
import './Whiteboard.css'
export type { HistoryEntry } from './history'

export function ConversationHistoryList({ tools, pastTools, compact = false }: { tools: HistoryEntry[]; pastTools: HistoryEntry[]; compact?: boolean }) {
  const boardRef = useRef<HTMLDivElement>(null)
  const follow = useRef(true)
  const contentRef = useRef<HTMLDivElement>(null)
  const scroller = useRef<WhiteboardAutoScroll>()
  const boardIDs = useRef<Set<string>>()

  useEffect(() => {
    const board = boardRef.current
    const content = contentRef.current
    if (!board || !content) return
    const current = createWhiteboardAutoScroll(board, content)
    scroller.current = current
    // 端末を回転させたときも、末尾を追っていた場合は新しい表示領域の末尾へ合わせる。
    const resize = new ResizeObserver(() => {
      if (!follow.current || board.clientHeight === 0) return
      current.stop()
      board.scrollTop = board.scrollHeight
    })
    resize.observe(board)
    return () => {
      resize.disconnect()
      current.stop()
      scroller.current = undefined
    }
  }, [])

  const events = useMemo(() => [...conversationEvents(pastTools), ...conversationEvents(tools)], [tools, pastTools])

  useEffect(() => {
    const board = boardRef.current
    const current = scroller.current
    const previous = boardIDs.current
    const currentIDs = new Set(events.map(event => event.id))
    boardIDs.current = currentIDs
    if (!board || !current || !follow.current) return
    if (compact || previous === undefined) {
      // 1行表示と初回表示は、末尾の行をそのまま表示する。
      board.scrollTop = board.scrollHeight
      return
    }
    if ([...currentIDs].some(id => !previous.has(id)) || !current.isActive()) {
      current.run(WHITEBOARD_FIXED_SPEED)
    }
  }, [events, compact])

  return (
    <div className={compact ? "live-board live-user-history" : "live-board"} ref={boardRef} aria-label={compact ? "ユーザー向け会話履歴" : "会話履歴"}
      tabIndex={events.length > 0 ? 0 : -1} data-remote-scroll onScroll={() => {
      const board = boardRef.current
      if (board) follow.current = board.scrollHeight - board.clientHeight - board.scrollTop < (compact ? 1 : 32)
    }}>
      <div className="live-board-content" ref={contentRef}>
        {events.map((event, index) => {
          const entry = event.entry
          const tone = entryTone(entry)
          const past = index < pastTools.length
          if (compact) return (
            <div key={event.id} className={`live-board-event live-tool-toast live-user-history-row ${tone}`}>
              <span className="live-tool-entry-title live-user-history-title">{entry.title}</span>
            </div>
          )
          return (
            <React.Fragment key={event.id}>
              {!!pastTools.length && index === pastTools.length && <div className="live-history-divider" role="separator" aria-label="今回の会話との区切り"><span>今回の会話</span></div>}
              <details className="live-board-event live-tool-entry" onToggle={event => {
                if (event.currentTarget.open) follow.current = false
              }}>
                <summary className={`live-tool-toast ${tone}`}>
                  <span className="live-tool-toast-tool">
                    <span className="live-tool-entry-title" title={entry.title ?? undefined}>{entry.title}</span>
                  </span>
                  <RoutingMarks entry={entry} />
                  <span className="live-tool-entry-status">▾</span>
                </summary>
                <div className="live-tool-entry-body">
                  <p>{new Date(event.timestamp).toLocaleString('ja-JP')}<br />Source: {entry.name}{entry.error && <><br />失敗: {entry.error}</>}</p>
                  {entry.kind === 'inbound' ? (entry.text && <><h3>Text</h3><pre>{entry.text}</pre></>) : !past && entry.media.mediaType.startsWith('image/') ? (
                    <img className="live-history-image"
                      src={apiURL(`/api/conversation/images/${encodeURIComponent(entry.media.mediaId)}`)} alt="会話に添付した画像" loading="lazy" />
                  ) : <div>{entry.media.mediaType.startsWith('image/') ? '画像ID' : 'メディアID'}: <code>{entry.media.mediaId}</code></div>}
                </div>
              </details>
            </React.Fragment>
          )
        })}
      </div>
    </div>
  )
}
