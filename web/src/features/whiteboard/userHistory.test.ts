import test from 'node:test'
import assert from 'node:assert/strict'
import { userHistoryEntries } from './userHistory.ts'
import { conversationEvents } from './history.ts'
import { activeRoutingMarks } from './routing.ts'
import type { ConversationRecord } from '../conversation/protocol.ts'

function record(id: string, changes: Partial<ConversationRecord> = {}): ConversationRecord {
  return { id, role: 'system', source: 'external_event', title: id, created_at: '2026-12-23T00:00:00Z', user_already_knows: false, ...changes }
}

test('発行元の見出しを保持し、表示対象だけを作成時刻順に並べる', () => {
  const records = [record('later', { created_at: '2026-12-23T01:00:00Z', title: '新着' }), record('hidden', { user_already_knows: true }), record('old', { user_already_knows: undefined }), record('speech', {role: 'user'}), record('earlier', { title: '先着' }), record('untitled', { title: '' })]
  const entries = userHistoryEntries(records)
  assert.deepEqual(conversationEvents(entries).map(e => [e.id, e.entry.title]), [['earlier', '先着'], ['untitled', ''], ['later', '新着']])
})


test('ユーザー向け履歴の対象は鉛筆印と一致する', () => {
  const records = ['system', 'tool', 'user_post', 'agent', 'agent_reply', 'background', 'user'].flatMap(role =>
    [true, false, undefined].map(user_already_knows => record(`${role}/${user_already_knows}`, { role, user_already_knows })))
  const entries = userHistoryEntries(records)
  assert.deepEqual(entries.map(item => item.id), ['system/false', 'tool/false', 'user_post/false', 'agent/false', 'agent_reply/false', 'background/false'])
  assert.deepEqual(entries.map(item => item.id), records.filter(item => activeRoutingMarks(item).some(mark => mark.key === 'user_already_knows')).map(item => item.id))
})
