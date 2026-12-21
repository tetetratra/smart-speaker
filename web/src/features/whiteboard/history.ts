import type { ConversationMediaRecord, ConversationRecord } from '../conversation/protocol.ts'

type ToolEntry = {
  kind: 'tool'
  id: string
  role: string
  call_id: string
  name: string
  title?: string | null
  arguments: string
  output: string
  error?: string
  started_at: string
}
type InboundEntry = {
  kind: 'inbound'
  id: string
  role: string
  name: string
  title?: string | null
  text: string
  error?: string
  started_at: string
}
type MediaEntry = {
  kind: 'media'
  id: string
  role: string
  name: string
  title?: string | null
  error?: string
  started_at: string
  media: ConversationMediaRecord
}
export type HistoryEntry = (ToolEntry | InboundEntry | MediaEntry) &
  Pick<ConversationRecord, 'response_author' | 'realtime_context' | 'model_should_respond' | 'user_already_knows' | 'model_already_knows' | 'subscribable' | 'retain_title_only'>

// historyEntries は記録から表示用の履歴を組み立てる。
// ツールの記録（tool）は呼び出しと結果を1件で持つので、引数と出力を出す。
// それ以外の記録（後から届いた結果や通知）は、本文を出す。
// 見出しは発行元が保存した title そのもの。source はホワイトボードへの書き込みなど、機能を識別する用途に残す。
export function historyEntries(records: Iterable<ConversationRecord>): HistoryEntry[] {
  return [...records].map((record): HistoryEntry => {
    const { id, role, response_author, realtime_context, model_should_respond, user_already_knows, model_already_knows, subscribable, retain_title_only } = record
    const base = { id, role, response_author, realtime_context, model_should_respond, user_already_knows, model_already_knows, subscribable, retain_title_only }
    if (record.record?.kind === 'media') {
      return {
        ...base, kind: 'media', name: record.source, title: record.title,
        error: record.error || undefined, started_at: record.created_at, media: record.record,
      }
    }
    return role === 'tool' ? {
      ...base, kind: 'tool', call_id: record.call_id ?? '', name: record.source,
      title: record.title, arguments: record.arguments ?? '', output: record.output ?? '',
      error: record.error || undefined, started_at: record.started_at ?? record.created_at,
    } : {
      ...base, kind: 'inbound', name: record.source,
      title: record.title, text: record.text ?? '', error: record.error || undefined, started_at: record.created_at,
    }
  })
}

export type EntryTone = 'tool' | 'background' | 'system' | 'failed' | 'user' | 'user_post' | 'agent'

// entryTone は項目の色を決める。error があれば Role によらず失敗（赤）、
// なければ Role ごとに色を分ける。
export function entryTone(entry: HistoryEntry): EntryTone {
  if (entry.error) return 'failed'
  if (entry.role === 'tool' || entry.role === 'background' || entry.role === 'user' || entry.role === 'user_post' || entry.role === 'agent') return entry.role
  return 'system'
}
export type BoardEvent =
  | { id: string; kind: 'board'; content: string }
  | { id: string; kind: 'history'; entry: HistoryEntry; timestamp: number }

// 会話履歴では、ホワイトボードの本文を展開せず、全記録を時刻順に並べる。
export function conversationEvents(entries: HistoryEntry[]): Extract<BoardEvent, { kind: 'history' }>[] {
  return [...entries].sort((a, b) => compareTime(a.started_at, b.started_at)).map(entry => ({
    id: `tool-${entry.id}`, kind: 'history', entry, timestamp: Date.parse(entry.started_at),
  }))
}

// 履歴全体から表示を組み立て、成功した表示指示の本文を呼び出し引数から取り出して直後に置く。
export function whiteboardEvents(tools: HistoryEntry[]): BoardEvent[] {
  return conversationEvents(tools).flatMap(event => {
    const entry = event.entry
    const events: BoardEvent[] = [event]
    if (entry.kind !== 'tool' || entry.error) return events
    switch (entry.name) {
      case 'set_whiteboard': {
        try {
          const args = JSON.parse(entry.arguments)
          const content = typeof args?.content === 'string' ? args.content.replaceAll('\\n', '\n').trim() : ''
          if (content) events.push({ id: `board-${entry.id}`, kind: 'board', content })
        } catch {
          // 引数を解釈できなくても呼び出し履歴は表示する。
        }
        break
      }
    }
    return events
  })
}

// Goの記録時刻はナノ秒まで持つ。同じミリ秒内の呼び出しも、結果の到着順によらず呼び出し順に並べる。
function compareTime(a: string, b: string): number {
  const milliseconds = Date.parse(a) - Date.parse(b)
  if (milliseconds !== 0) return milliseconds
  const remainder = (value: string) => Number((value.match(/\.(\d+)/)?.[1] ?? '').padEnd(9, '0').slice(3))
  return remainder(a) - remainder(b)
}
