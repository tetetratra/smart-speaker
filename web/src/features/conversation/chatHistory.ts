import type { ConversationRecord } from './protocol.ts'
import { conversationEvents, historyEntries, type HistoryEntry } from '../whiteboard/history.ts'
import { shouldShowToUser } from '../whiteboard/routing.ts'

export type ChatRow = { id: string; side: 'user' | 'assistant' | 'event'; timestamp: number; entries: HistoryEntry[] }

// 頭脳AIは音声端末の有無に関わらず確定した回答を記録する。読み上げ区間とは二重に表示しない。
// 実際の音声区間は従来の履歴画面に残り、会話AIの一次応答はそのままチャットに表示する。
export function chatRows(records: Iterable<ConversationRecord>): ChatRow[] {
  const byID = new Map([...records].map(record => [record.id, record]))
  const rows: ChatRow[] = []
  for (const { entry, timestamp } of conversationEvents(historyEntries(byID.values()))) {
    const original = byID.get(entry.id)!
    let side: ChatRow['side'] | undefined
    if (entry.role === 'user' || (entry.role === 'user_post' && entry.name === 'text_input')) side = 'user'
    else if (entry.role === 'agent_reply' && !original.recipient && !entry.error) side = 'assistant'
    else if (entry.role === 'agent' && !entry.title?.startsWith('頭脳AI: ')) side = 'assistant'
    else if (entry.role !== 'agent' && (shouldShowToUser(entry) || (entry.error && entry.user_already_knows !== true))) side = 'event'
    if (!side) continue
    if (side !== 'event' && entry.kind === 'inbound' && !entry.text.trim()) continue
    if (side === 'event' && !entry.title) continue
    const previous = rows.at(-1)
    // 画像と本文は同一HTTP投稿で同じ時刻を持つ。別投稿・別発話は混ぜない。
    if (side === 'user' && entry.name === 'text_input' && previous?.side === side &&
        previous.entries.every(item => item.name === 'text_input' && item.created_at === entry.created_at)) {
      previous.entries.push(entry)
    } else rows.push({ id: entry.id, side, timestamp, entries: [entry] })
  }
  return rows
}
