import test from 'node:test'
import assert from 'node:assert/strict'
import type { ConversationRecord } from './protocol.ts'
import { eventToastReducer } from './eventToasts.ts'
import { activeRoutingMarks } from '../whiteboard/routing.ts'

const record = (id: string, fields: Partial<ConversationRecord> = {}): ConversationRecord => ({
  id, role: 'system', source: 'custom_event', title: id, created_at: '2026-12-23T00:00:00Z', ...fields,
})

test('トーストの対象は鉛筆印と一致し、falseが明示された音声発話以外だけを表示する', () => {
  const records = ['system', 'tool', 'user_post', 'agent', 'agent_reply', 'background', 'user'].flatMap(role =>
    [true, false, undefined].map(user_already_knows => record(`${role}/${user_already_knows}`, { role, user_already_knows })))
  const toasts = eventToastReducer([], { type: 'records', records })
  assert.deepEqual(toasts.map(item => item.id), ['system/false', 'tool/false', 'user_post/false', 'agent/false', 'agent_reply/false', 'background/false'])
  assert.deepEqual(toasts, records.filter(item => activeRoutingMarks(item).some(mark => mark.key === 'user_already_knows')))
})

test('まとめて届いた通知と後から届いた通知を、受信順に一件ずつ取り出す', () => {
  const first = record('first', { user_already_knows: false })
  const second = record('second', { user_already_knows: false })
  const third = record('third', { user_already_knows: false })
  const initial = eventToastReducer([], { type: 'records', records: [first, record('known', { user_already_knows: true }), second] })
  const appended = eventToastReducer(initial, { type: 'records', records: [third] })
  assert.deepEqual(initial, [first, second])
  assert.deepEqual(appended, [first, second, third])
  const next = eventToastReducer(appended, { type: 'dismiss', id: first.id })
  assert.deepEqual(next, [second, third])
  assert.deepEqual(eventToastReducer(eventToastReducer(next, { type: 'dismiss', id: second.id }), { type: 'dismiss', id: third.id }), [])
})

test('閉じた通知の古いタイマーでは次の通知を消さない', () => {
  const queue = [record('next', { user_already_knows: false })]
  assert.equal(eventToastReducer(queue, { type: 'dismiss', id: 'previous' }), queue)
})

test('見出しが空の通知も、フィールドの表示条件だけで対象にする', () => {
  const untitled = record('untitled', { title: '', user_already_knows: false })
  assert.deepEqual(eventToastReducer([], { type: 'records', records: [untitled] }), [untitled])
})
