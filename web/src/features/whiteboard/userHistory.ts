import type { ConversationRecord } from '../conversation/protocol.ts'
import { historyEntries } from './history.ts'
import { shouldShowToUser } from './routing.ts'

// トースト・履歴画面の鉛筆印と同じ表示条件、同じ見出しを使う。
export function userHistoryEntries(records: Iterable<ConversationRecord>) {
  return historyEntries([...records].filter(shouldShowToUser))
}
