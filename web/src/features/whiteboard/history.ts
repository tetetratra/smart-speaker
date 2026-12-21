import type { ConversationRecord } from '../conversation/protocol.ts'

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
  images?: ConversationRecord['images']
  id: string
  role: string
  name: string
  title?: string | null
  text: string
  error?: string
  started_at: string
}
export type HistoryEntry = (ToolEntry | InboundEntry) &
  Pick<ConversationRecord, 'response_author' | 'realtime_context' | 'model_should_respond' | 'user_already_knows' | 'model_already_knows' | 'subscribable' | 'omit_from_past_history'>

// historyEntries は記録から表示用の履歴を組み立てる。
// ツールの記録（tool）は呼び出しと結果を1件で持つので、引数と出力を出す。
// それ以外の記録（後から届いた結果や通知）は、本文を出す。
// 見出しの名前は、ツールかどうかによらず記録の source（中身を作った機能）をそのまま出す。
// 名前付きのHTTP入力と返答は、折りたたんだまま相手を識別できるよう見出しに添える。
export function historyEntries(records: Iterable<ConversationRecord>): HistoryEntry[] {
  return [...records].map((record): HistoryEntry => {
    const { id, role, response_author, realtime_context, model_should_respond, user_already_knows, model_already_knows, subscribable, omit_from_past_history } = record
    const base = { id, role, response_author, realtime_context, model_should_respond, user_already_knows, model_already_knows, subscribable, omit_from_past_history }
    return role === 'tool' ? {
      ...base, kind: 'tool', call_id: record.call_id ?? '', name: record.source,
      title: record.title, arguments: record.arguments ?? '', output: record.output ?? '',
      error: record.error || undefined, started_at: record.started_at ?? record.created_at,
    } : {
      ...base, kind: 'inbound', name: record.source,
      title: conversationTitle(record), text: record.text, images: record.images, error: record.error || undefined, started_at: record.created_at,
    }
  })
}

function conversationTitle(record: ConversationRecord): string | undefined {
  if (record.source === 'http' && record.sender) return `${record.sender}から`
  if (record.source === 'brain' && record.recipient) return `${record.recipient}宛て`
  return record.title
}

export function speechLabel(entry: HistoryEntry): string {
  if (entry.role === 'user') return 'ユーザー'
  if (entry.response_author === 'realtime') return '会話AI'
  if (entry.response_author === 'brain') return '頭脳AI'
  return 'AI'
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
