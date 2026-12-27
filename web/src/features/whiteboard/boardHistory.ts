import type { ConversationRecord } from '../conversation/protocol.ts'
import type { WhiteboardBlocks } from './useWhiteboard.ts'
import { conversationEvents, historyEntries } from './history.ts'

export type BoardHistoryEntry = { id: string; blocks: WhiteboardBlocks }

// set_whiteboard の成功時の既存実行記録から、書き込んだブロックを復元する。
function recordedBlocks(text: string): WhiteboardBlocks | undefined {
  const prefix = 'set_whiteboard: '
  const suffix = ' → {}'
  if (!text.startsWith(prefix) || !text.endsWith(suffix)) return
  try {
    const args = JSON.parse(text.slice(prefix.length, -suffix.length))
    if (Array.isArray(args.blocks) && args.blocks.every((block: unknown) => block && typeof block === 'object' && typeof (block as { type?: unknown }).type === 'string')) return args.blocks.map(normalizeBlock)
    if (typeof args.content === 'string') {
      const content = args.content.replaceAll('\\n', '\n').trim()
      if (content) return [{ type: 'markdown', text: content }]
    }
  } catch { /* 解析できない過去の記録は描画しない。 */ }
}

// Goで検証・保存される描画項目だけを復元し、引数に混じった未知の項目を渡さない。
function normalizeBlock(block: WhiteboardBlocks[number]): WhiteboardBlocks[number] {
  const { type } = block
  if (type === 'markdown') return { type, text: block.text }
  if (type === 'html') return { type, html: block.html }
  if (type === 'image') return { type, image_url: block.image_url, alt_text: block.alt_text }
  if (type === 'table') return { type, rows: Array.isArray(block.rows) ? block.rows.map(row => Array.isArray(row) ? row.map(cell => ({ type: cell.type, text: cell.text })) : row) : block.rows }
  return { type }
}

// 現在のボードは別の最新スナップショットで表示するため同じ更新を二度描画しない。
// Go 側の並びと引数のキー順が異なっても内容が同じなら同一と判定する。
function canonical(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(canonical)
  if (value && typeof value === 'object') return Object.fromEntries(Object.entries(value).sort(([a], [b]) => a.localeCompare(b)).map(([key, child]) => [key, canonical(child)]))
  return value
}
export function previousBoards(records: Iterable<ConversationRecord>, current: WhiteboardBlocks): BoardHistoryEntry[] {
  const history = conversationEvents(historyEntries(records)).flatMap(({ entry }) => {
    if (entry.role !== 'tool' || entry.name !== 'set_whiteboard' || entry.error || entry.kind !== 'inbound') return []
    const blocks = recordedBlocks(entry.text)
    return blocks ? [{ id: entry.id, blocks }] : []
  })
  // 履歴差分が最新ボード通知より先に届く場合は、現在値より新しい記録を
  // 過去のボードとして先に表示しない。最新値が先に届いた場合は全件を残す。
  const currentJSON = JSON.stringify(canonical(current.map(normalizeBlock)))
  const match = history.findLastIndex(entry => JSON.stringify(canonical(entry.blocks)) === currentJSON)
  return match < 0 ? history : history.slice(0, match)
}
