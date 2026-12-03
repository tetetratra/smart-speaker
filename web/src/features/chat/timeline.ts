import type { ConversationRecord } from '../conversation/protocol.ts'
import { historyEntries, whiteboardEvents, type HistoryEntry } from '../whiteboard/history.ts'

// チャット画面のタイムラインに並べる項目。
// input はユーザーの入力（チャットで打ったもの、または音声で話したもの）、answer は返答の本文
// （チャットへの頭脳AIの返答は Markdown、スピーカーが話した分は読み上げた文）。
// history はツールの呼び出しや後から届いた知らせ、board はホワイトボードに書いた内容。
export type TimelineItem =
  | { kind: 'input'; id: string; text: string; voice: boolean }
  | { kind: 'answer'; id: string; text: string; voice: boolean }
  | { kind: 'history'; id: string; entry: HistoryEntry }
  | { kind: 'board'; id: string; content: string }

// hiddenSources は、タイムラインに出さない記録の出どころ。
// セッション開始の目印と、頭脳AIが音声で話させるために書いた内容（話した文は realtime の agent として別に残る）は、内部向けの記録なので出さない。
const hiddenSources = new Set(['realtime_session', 'brain'])

// mergeRecords は、届いた記録を ID でまとめて足す。同じ ID が届いても重複させない。
export function mergeRecords(current: Map<string, ConversationRecord>, records: ConversationRecord[]): Map<string, ConversationRecord> {
  const next = new Map(current)
  for (const record of records) {
    if (record && typeof record.id === 'string') next.set(record.id, record)
  }
  return next
}

// timelineItems は、会話の記録を時刻順に並べ、タイムラインの項目にする。
// スピーカーの読み上げは区間ごとに記録されるので、同じ世代で続いているものは1つの本文にまとめる。
export function timelineItems(records: Iterable<ConversationRecord>): TimelineItem[] {
  const sorted = [...records].filter(record => !hiddenSources.has(record.source))
    .sort((a, b) => Date.parse(a.created_at) - Date.parse(b.created_at))
  const items: TimelineItem[] = []
  let speech: { item: Extract<TimelineItem, { kind: 'answer' }>; generation?: number } | undefined
  for (const record of sorted) {
    const voice = record.source !== 'chat'
    if (record.role === 'agent' && voice) {
      if (speech && speech.generation === record.generation_id && items[items.length - 1] === speech.item) {
        speech.item.text += record.text
        continue
      }
      const item = { kind: 'answer' as const, id: record.id, text: record.text, voice }
      items.push(item)
      speech = { item, generation: record.generation_id }
      continue
    }
    if (record.role === 'user') {
      items.push({ kind: 'input', id: record.id, text: record.text, voice })
      continue
    }
    if (record.role === 'agent') {
      items.push({ kind: 'answer', id: record.id, text: record.text, voice })
      continue
    }
    for (const event of whiteboardEvents(historyEntries([record]))) {
      items.push(event.kind === 'board' ? { kind: 'board', id: event.id, content: event.content } : { kind: 'history', id: event.id, entry: event.entry })
    }
  }
  return items
}

// pendingInput は、返答をまだ待っているチャットの入力の ID を返す。待っていなければ undefined。
// 最後のチャットの入力より後に、チャットへの返答（停止やエラーのときの文を含む）がなければ待っている。
export function pendingInput(records: Iterable<ConversationRecord>): string | undefined {
  let pending: string | undefined
  for (const record of [...records].sort((a, b) => Date.parse(a.created_at) - Date.parse(b.created_at))) {
    if (record.source !== 'chat') continue
    if (record.role === 'user') pending = record.id
    if (record.role === 'agent') pending = undefined
  }
  return pending
}
