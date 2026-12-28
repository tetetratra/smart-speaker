import test from 'node:test'
import assert from 'node:assert/strict'
import { chatRows } from './chatHistory.ts'
import type { ConversationRecord } from './protocol.ts'

const record = (id: string, role: string, extra: Partial<ConversationRecord> = {}): ConversationRecord => ({
  id, role, source: 'realtime', created_at: '2026-01-01T00:00:00Z', text: id, ...extra,
})

test('音声発話・文字・画像・回答・イベントを保存時刻順に表示し、頭脳AIの読み上げを重複表示しない', () => {
  const records = [
    record('tool', 'tool', { title: '天気を取得', user_already_knows: false, created_at: '2026-01-01T00:00:02Z' }),
    record('voice', 'user'),
    record('image', 'user_post', { source: 'text_input', record: {kind:'media', mediaId:'sample', mediaType:'image/png', sizeBytes:12 }, created_at: '2026-01-01T00:00:01Z' }),
    record('text', 'user_post', { source: 'text_input', created_at: '2026-01-01T00:00:01Z' }),
    record('ack', 'agent', { title: '会話AI: 調べるね', created_at: '2026-01-01T00:00:01.5Z' }),
    record('brain', 'agent_reply', { created_at: '2026-01-01T00:00:03Z' }),
    record('playback', 'agent', { title: '頭脳AI: 回答', created_at: '2026-01-01T00:00:04Z' }),
    record('hidden', 'background', { user_already_knows: true }),
    record('external', 'agent_reply', { recipient: 'external-agent' }),
  ]
  assert.deepEqual(chatRows(records).map(row => [row.side, row.entries.map(entry => entry.id)]), [
    ['user', ['voice']], ['user', ['image', 'text']], ['assistant', ['ack']], ['event', ['tool']], ['assistant', ['brain']],
  ])
  assert.equal(records.length, 9)
})

test('エラーをイベントとして表示し、音声なしでも確定した回答を表示する', () => {
  const rows = chatRows([
    record('text', 'user_post', { source: 'text_input' }),
    record('error', 'tool', { error: '失敗', title: '検索エラー' }),
    record('empty', 'agent_reply', { text: '' }),
    record('brain', 'agent_reply', { text: '音声なしでも回答を表示' }),
  ])
  assert.deepEqual(rows.map(row => [row.id, row.side]), [['text', 'user'], ['error', 'event'], ['brain', 'assistant']])
})


test('内部アクションの成功・失敗は記録に残っていてもチャットに出さない', () => {
  const records = [
    record('child', 'tool', { title: '子アクション', user_already_knows: true }),
    record('failed-child', 'tool', { title: '子アクション失敗', error: '失敗', user_already_knows: true }),
    record('root', 'tool', { title: '直接実行', user_already_knows: false }),
    record('failed-root', 'tool', { title: '直接実行失敗', error: '失敗', user_already_knows: false }),
    record('schedule', 'system', { title: 'スケジュール開始', user_already_knows: false }),
  ]
  assert.deepEqual(chatRows(records).map(row => row.id), ['root', 'failed-root', 'schedule'])
  assert.equal(records.length, 5)
})
