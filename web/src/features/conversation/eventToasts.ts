import type { ConversationRecord } from './protocol.ts'
import { shouldShowOnWhiteboard } from '../whiteboard/routing.ts'

export const eventToastDurationMs = 5_000

type ToastEvent =
  | { type: 'records'; records: ConversationRecord[] }
  | { type: 'dismiss'; id: string }

// 受信順を保ち、連続して届いた通知も一件ずつ表示する。
export function eventToastReducer(queue: ConversationRecord[], event: ToastEvent): ConversationRecord[] {
  if (event.type === 'records') return [...queue, ...event.records.filter(shouldShowOnWhiteboard)]
  // 閉じる操作の直後に前のタイマーが発火しても、次の通知は消さない。
  return queue[0]?.id === event.id ? queue.slice(1) : queue
}
