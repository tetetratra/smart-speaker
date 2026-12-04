import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { HistoryEntryView } from '../whiteboard/HistoryEntryView'
import { pendingInput, timelineItems, type TimelineItem } from './timeline'
import { useChatSession } from './useChatSession'
import { useVoiceInput } from './useVoiceInput'
import './ChatScreen.css'

// ChatScreen は、スマホで開いて使うチャット画面。入力は頭脳AIへ直接届き、返答はテキストで出る。
// スピーカーとの会話も同じ履歴なので、タイムラインには音声でのやりとりも並べる。
export function ChatScreen() {
  const { connection, records, send, stop } = useChatSession()
  const items = useMemo(() => timelineItems(records.values()), [records])
  const pending = useMemo(() => pendingInput(records.values()), [records])
  // 停止しても返答が届かない（サーバーが再起動して依頼が消えたなど）ときに待ち続けないよう、停止した入力は待たない。
  const [dismissed, setDismissed] = useState<string>()
  const waiting = pending !== undefined && pending !== dismissed
  const [text, setText] = useState('')
  // 起こした文は、打ちかけの文の後ろに足す。
  const voice = useVoiceInput(spoken => setText(current => current.trim() ? `${current.trimEnd()} ${spoken}` : spoken))
  const height = useViewportHeight()
  const timelineRef = useRef<HTMLDivElement>(null)
  const follow = useRef(true)

  // 末尾を見ているときだけ、新しい項目や入力欄の高さの変化に合わせて末尾へ送る。
  useLayoutEffect(() => {
    const timeline = timelineRef.current
    if (timeline && follow.current) timeline.scrollTop = timeline.scrollHeight
  }, [items, waiting, height])

  const submit = () => {
    const value = text.trim()
    if (!value || waiting || connection !== 'online') return
    send(value)
    setText('')
    follow.current = true
  }

  return (
    <div className="chat-frame" style={height ? { height } : undefined}>
      <header className="chat-header">
        <span className={`chat-status chat-status-${connection}`} aria-hidden="true" />
        <span className="chat-title">スマートスピーカー</span>
        {connection !== 'online' && <span className="chat-connection">{connection === 'connecting' ? '接続中…' : '再接続を待っています'}</span>}
      </header>
      <div className="chat-timeline" ref={timelineRef} onScroll={() => {
        const timeline = timelineRef.current
        if (timeline) follow.current = timeline.scrollHeight - timeline.clientHeight - timeline.scrollTop < 32
      }}>
        {items.length > 0 && <div className="chat-memorized">これより前の会話は、長期メモリに移しています</div>}
        {items.map(item => <TimelineItemView key={item.id} item={item} onOpen={() => { follow.current = false }} />)}
        {waiting && <div className="chat-thinking">考え中…</div>}
      </div>
      {voice.error && <div className="chat-error" role="alert">{voice.error}</div>}
      <form className="chat-composer" onSubmit={event => {
        event.preventDefault()
        submit()
      }}>
        <textarea
          className="chat-input"
          rows={1}
          value={text}
          placeholder="メッセージを入力"
          aria-label="メッセージ"
          onChange={event => setText(event.target.value)}
        />
        <button
          type="button"
          className={`chat-button${voice.state === 'recording' ? ' chat-recording' : ''}`}
          aria-label={voice.state === 'recording' ? '録音を止める' : '音声で入力'}
          aria-pressed={voice.state === 'recording'}
          disabled={voice.state === 'transcribing'}
          onClick={voice.toggle}
        >{voice.state === 'transcribing' ? '…' : '🎤'}</button>
        {waiting
          ? <button type="button" className="chat-button" aria-label="停止" onClick={() => {
            stop()
            setDismissed(pending)
          }}>■</button>
          : <button type="submit" className="chat-button chat-send" aria-label="送信" disabled={!text.trim() || connection !== 'online'}>↑</button>}
      </form>
    </div>
  )
}

function TimelineItemView({ item, onOpen }: { item: TimelineItem; onOpen: () => void }) {
  switch (item.kind) {
    case 'input':
      return (
        <div className="chat-input-bubble">
          {item.voice && <div className="chat-tag">🎤 音声</div>}
          {item.text}
        </div>
      )
    case 'answer':
      return item.voice
        ? <div className="chat-answer"><div className="chat-tag">🔊 スピーカー</div>{item.text}</div>
        : <div className="chat-answer chat-markdown"><ReactMarkdown remarkPlugins={[remarkGfm]}>{item.text}</ReactMarkdown></div>
    case 'board':
      return <div className="chat-board">{item.content}</div>
    case 'history':
      return <HistoryEntryView entry={item.entry} timestamp={Date.parse(item.entry.started_at)} onOpen={onOpen} />
  }
}

// useViewportHeight は、見えている部分の高さを返す。
// iOS の Safari では、キーボードを出しても画面の高さ（100dvh）が変わらず入力欄が隠れるので、visualViewport の高さに合わせる。
function useViewportHeight(): number | undefined {
  const [height, setHeight] = useState(() => window.visualViewport?.height)
  useEffect(() => {
    const viewport = window.visualViewport
    if (!viewport) return
    const update = () => {
      setHeight(viewport.height)
      // キーボードを出したときにページごとずれた位置を戻す。
      window.scrollTo(0, 0)
    }
    viewport.addEventListener('resize', update)
    return () => viewport.removeEventListener('resize', update)
  }, [])
  return height
}
