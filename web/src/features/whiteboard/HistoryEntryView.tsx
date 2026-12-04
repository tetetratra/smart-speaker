import React from 'react'
import { entryTone, type HistoryEntry } from './history'
import './Whiteboard.css'

function prettyJSON(value: string) {
  if (!value) return '（なし）'
  try { return JSON.stringify(JSON.parse(value), null, 2) } catch { return value }
}

// HistoryEntryView は、ツールの呼び出しや後から届いた知らせを、1行に折りたたんで出す。開くと引数と結果（知らせなら本文）が見える。
// ホワイトボードとチャット画面のタイムラインで使う。onOpen は開いたときに呼ぶ。
export function HistoryEntryView({ entry, timestamp, onOpen }: { entry: HistoryEntry; timestamp: number; onOpen?: () => void }) {
  const title = entry.title?.trim()
  const tone = entryTone(entry)
  return (
    <details className="live-board-event live-tool-entry" onToggle={event => {
      if (event.currentTarget.open) onOpen?.()
    }}>
      <summary className={`live-tool-toast ${tone}`}>
        <span className="live-tool-toast-tool">
          <span className="live-tool-entry-name">{entry.name}{title && ': '}</span>
          {title && <span className="live-tool-entry-title" title={entry.title!}>{title}</span>}
        </span>
        <span className="live-tool-entry-status">▾</span>
      </summary>
      <div className="live-tool-entry-body">
        {entry.kind === 'inbound' ? <>
          <p>{new Date(timestamp).toLocaleString('ja-JP')}<br />出どころ: {entry.name}{entry.error && <><br />失敗: {entry.error}</>}</p>
          <h3>モデルに渡した本文</h3>
          <pre>{entry.text}</pre>
        </> : <>
          <p>{new Date(timestamp).toLocaleString('ja-JP')}{entry.error && '（失敗）'}<br />呼び出しID: {entry.call_id || '（なし）'}</p>
          <h3>引数</h3>
          <pre>{prettyJSON(entry.arguments)}</pre>
          <h3>レスポンス</h3>
          <pre>{prettyJSON(entry.output)}</pre>
        </>}
      </div>
    </details>
  )
}
