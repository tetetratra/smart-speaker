import type { ConversationMediaRecord, ConversationRecord } from '../conversation/protocol.ts'

type HistoryFields = {
  id: string
  role: string
  name: string
  title?: string | null
  error?: string
  created_at: string
} & Pick<ConversationRecord, 'realtime_context' | 'model_should_respond' | 'user_already_knows' | 'model_already_knows' | 'subscribable' | 'retain_title_only'>

export type HistoryEntry = HistoryFields & (
  { kind: 'inbound'; text: string } |
  { kind: 'media'; media: ConversationMediaRecord }
)

// 行のタイトルと本文は発行元が記録した値をそのまま表示する。
export function historyEntries(records: Iterable<ConversationRecord>): HistoryEntry[] {
  return [...records].map((record): HistoryEntry => {
    const { id, role, source, title, error, created_at, realtime_context, model_should_respond, user_already_knows, model_already_knows, subscribable, retain_title_only } = record
    const base = { id, role, name: source, title, error, created_at, realtime_context, model_should_respond, user_already_knows, model_already_knows, subscribable, retain_title_only }
    return record.record?.kind === 'media'
      ? { ...base, kind: 'media', media: record.record }
      : { ...base, kind: 'inbound', text: record.text ?? '' }
  })
}

export type EntryTone = 'tool' | 'background' | 'system' | 'failed' | 'user' | 'user_post' | 'agent' | 'agent_reply'

// entryTone は項目の色を決める。error があれば Role によらず失敗（赤）、
// なければ Role ごとに色を分ける。
export function entryTone(entry: HistoryEntry): EntryTone {
  if (entry.error) return 'failed'
  if (entry.role === 'tool' || entry.role === 'background' || entry.role === 'user' || entry.role === 'user_post' || entry.role === 'agent' || entry.role === 'agent_reply') return entry.role
  return 'system'
}
export function conversationEvents(entries: HistoryEntry[]) {
  return [...entries].sort((a, b) => compareTime(a.created_at, b.created_at)).map(entry => ({
    id: entry.id, entry, timestamp: Date.parse(entry.created_at),
  }))
}

// 同じミリ秒内でも、Go が保存したナノ秒まで使って作成順に並べる。
function compareTime(a: string, b: string): number {
  const milliseconds = Date.parse(a) - Date.parse(b)
  if (milliseconds !== 0) return milliseconds
  const remainder = (value: string) => Number((value.match(/\.(\d+)/)?.[1] ?? '').padEnd(9, '0').slice(3))
  return remainder(a) - remainder(b)
}
