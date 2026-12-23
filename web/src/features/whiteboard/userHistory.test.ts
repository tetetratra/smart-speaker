import test from 'node:test'
import assert from 'node:assert/strict'
import { userHistoryEntries } from './userHistory.ts'
import { conversationEvents } from './history.ts'
import type { ConversationRecord } from '../conversation/protocol.ts'

function record(id: string, changes: Partial<ConversationRecord> = {}): ConversationRecord {
  return { id, role: 'system', source: 'external_event', title: id, created_at: '2026-12-23T00:00:00Z', user_already_knows: false, ...changes }
}

test('表示対象はトースト・鉛筆印と同じ条件で、発行元の見出しを保持する', () => {
  const records = [record('later', { created_at: '2026-12-23T01:00:00Z', title: '新着' }), record('hidden', { user_already_knows: true }), record('old', { user_already_knows: undefined }), record('speech', {role: 'user'}), record('earlier', { title: '先着' }), record('untitled', { title: '' })]
  const entries = userHistoryEntries(records)
  assert.deepEqual(conversationEvents(entries).map(e => [e.id, e.entry.title]), [['earlier', '先着'], ['untitled', ''], ['later', '新着']])
})
