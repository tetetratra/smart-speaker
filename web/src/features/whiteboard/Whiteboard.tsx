import React, { useEffect, useMemo, useRef } from 'react'
import type { PlaybackSpeech } from '../conversation/sessionReducer'
import { createWhiteboardAutoScroll, whiteboardScrollSpeed, WHITEBOARD_FIXED_SPEED, type SpeechTiming, type WhiteboardAutoScroll } from './autoScroll'
import { conversationEvents, entryTone, type HistoryEntry } from './history'
import { apiURL } from '../../shared/backend'
import { RoutingMarks } from './RoutingMarks'
import './Whiteboard.css'
export type { HistoryEntry } from './history'

// speech は今再生中の読み上げ区間。書き込みのスクロールの速さを読み上げに合わせるのに使う。
export function Whiteboard({ tools, pastTools, speech, history = false }: { tools: HistoryEntry[]; pastTools?: HistoryEntry[]; speech?: PlaybackSpeech; history?: boolean }) {
  const boardRef = useRef<HTMLDivElement>(null)
  const follow = useRef(true)
  const contentRef = useRef<HTMLDivElement>(null)
  const scroller = useRef<WhiteboardAutoScroll>()
  const speechTiming = useRef<SpeechTiming>()
  const boardIDs = useRef<Set<string>>()

  useEffect(() => {
    const board = boardRef.current
    const content = contentRef.current
    if (!board || !content) return
    const current = createWhiteboardAutoScroll(board, content)
    scroller.current = current
    return () => {
      current.stop()
      scroller.current = undefined
    }
  }, [])

  // 読み上げ区間が始まったら、スクロール中であればその区間に合わせて速さを計算し直す。
  // 割り込みで読み上げが止まっても速さは変えず、そのまま末尾までスクロールし切る。
  useEffect(() => {
    if (!speech) {
      speechTiming.current = undefined
      return
    }
    const timing = { startedAt: Date.now(), durationMs: speech.durationMs }
    speechTiming.current = timing
    const current = scroller.current
    if (current?.isActive()) current.run(whiteboardScrollSpeed(current.distance(), timing, timing.startedAt))
  }, [speech])

  const events = useMemo(() => history ? [...conversationEvents(pastTools ?? []), ...conversationEvents(tools)] : conversationEvents(tools), [tools, pastTools, history])

  useEffect(() => {
    const board = boardRef.current
    const current = scroller.current
    const previous = boardIDs.current
    const currentIDs = new Set(events.map(event => event.id))
    boardIDs.current = currentIDs
    if (!board || !current || !follow.current) return
    if (previous === undefined) {
      // 最初の表示では、既にある内容の末尾へそのまま移る。
      board.scrollTop = board.scrollHeight
      return
    }
    if ([...currentIDs].some(id => !previous.has(id))) {
      // 新しい記録が届いたら、読み上げ中の速度に合わせて下へ移る。
      current.run(whiteboardScrollSpeed(current.distance(), speechTiming.current, Date.now()))
    } else if (!current.isActive()) {
      // ツール呼び出しの表示は高さがほぼ決まっているので、決まった速さで動かす。
      current.run(WHITEBOARD_FIXED_SPEED)
    }
  }, [events])

  return (
    <div className="live-board" ref={boardRef} aria-label={history ? '会話履歴' : 'ホワイトボード'} onScroll={() => {
      const board = boardRef.current
      if (board) follow.current = board.scrollHeight - board.clientHeight - board.scrollTop < 32
    }}>
      <div className="live-board-content" ref={contentRef}>
        {events.map((event, index) => {
          const entry = event.entry
          const tone = !history && (entry.role === 'user' || entry.role === 'agent') && !entry.error ? 'system' : entryTone(entry)
          const past = history && index < (pastTools?.length ?? 0)
          return (
            <React.Fragment key={event.id}>
              {history && !!pastTools?.length && index === pastTools.length && <div className="live-history-divider" role="separator" aria-label="今回の会話との区切り"><span>今回の会話</span></div>}
              <details className="live-board-event live-tool-entry" onToggle={event => {
                if (event.currentTarget.open) follow.current = false
              }}>
                <summary className={`live-tool-toast ${tone}`}>
                  <span className="live-tool-toast-tool">
                    <span className="live-tool-entry-title" title={entry.title ?? undefined}>{entry.title}</span>
                  </span>
                  {history && <RoutingMarks entry={entry} />}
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
