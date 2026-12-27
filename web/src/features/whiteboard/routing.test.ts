import test from 'node:test'
import assert from 'node:assert/strict'
import { activeRoutingMarks } from './routing.ts'
import { historyEntries } from './history.ts'

test('有効な印だけを会話AI・頭脳AI・ホワイトボードの順に出す', () => {
  assert.deepEqual(activeRoutingMarks({ role: 'user_post' }), [])
  assert.deepEqual(activeRoutingMarks({ role: 'user_post', realtime_context: false, model_should_respond: false, user_already_knows: true }), [])
  assert.deepEqual(activeRoutingMarks({ role: 'user_post', realtime_context: true, model_should_respond: false, user_already_knows: false }).map(mark => mark.key), ['realtime_context', 'user_already_knows'])
  assert.deepEqual(activeRoutingMarks({ role: 'user_post', realtime_context: false, model_should_respond: true, user_already_knows: false }).map(mark => mark.key), ['model_should_respond', 'user_already_knows'])
  assert.deepEqual(activeRoutingMarks({ role: 'user', user_already_knows: false }), [])
})

test('再送しない記録と購読可能な記録の印は明示的な true で出す', () => {
  assert.deepEqual(activeRoutingMarks({ role: 'user', model_already_knows: false, subscribable: false }), [])
  assert.deepEqual(activeRoutingMarks({ role: 'user', model_already_knows: true }).map(mark => mark.key), ['model_already_knows'])
  assert.deepEqual(activeRoutingMarks({ role: 'system', subscribable: true }).map(mark => mark.key), ['subscribable'])
})

test('履歴の5つの値を順序を保って印にする', () => {
  const active = {
    id: 'five', role: 'system', source: 'custom_event', text: 'テスト', created_at: '2026-12-20T00:00:00Z',
    realtime_context: true, model_should_respond: true, user_already_knows: false, model_already_knows: true, subscribable: true,
  }
  const [entry] = historyEntries([active])
  assert.deepEqual(activeRoutingMarks(entry).map(mark => mark.key),
    ['realtime_context', 'model_should_respond', 'user_already_knows', 'model_already_knows', 'subscribable'])
})

test('見出しだけを残す記録にだけゴミ箱を出す', () => {
  const record = { id: 'retained', role: 'tool', source: 'run_shell', text: '結果', created_at: '2026-12-20T00:00:00Z' }
  const entries = historyEntries([record, { ...record, retain_title_only: false }, { ...record, retain_title_only: true }])
  assert.deepEqual(entries.map(entry => activeRoutingMarks(entry).map(mark => mark.key)), [[], [], ['retain_title_only']])
})

test('AI側の処理の印はAIが生成と表示する', () => {
  const [mark] = activeRoutingMarks({ role: 'system', model_already_knows: true })
  assert.equal(mark.label, 'AIが生成')
})

test('見出し化の印は原本を削除せずAI入力だけを省略することを示す', () => {
  const [mark] = activeRoutingMarks({ role: 'tool', retain_title_only: true })
  assert.equal(mark.label, '過去の会話ではAIに詳細を渡さない')
  assert.ok('help' in mark && mark.help.includes('原本は履歴に保存したまま'))
})

test('鉛筆の説明はユーザーに見せると表示する', () => {
  const [mark] = activeRoutingMarks({ role: 'system', user_already_knows: false })
  assert.equal(mark.label, 'ユーザーに見せる')
})

test('参考情報の印は判断AIに渡すと表示する', () => {
  const [mark] = activeRoutingMarks({ role: 'user_post', realtime_context: true })
  assert.equal(mark.label, '判断AIに渡す')
})

test('ツール取得画像も本文と同じフラグの印を表示する', () => {
  const media = { kind: 'media' as const, mediaId: 'fixture', mediaType: 'image/jpeg', sizeBytes: 10 }
  const [entry] = historyEntries([{
    id: 'capture', role: 'tool', source: 'capture_screen', created_at: '2026-12-20T00:00:00Z',
    record: media, user_already_knows: false, model_already_knows: true, retain_title_only: true,
  }])
  assert.equal(entry.kind, 'media')
  assert.deepEqual(activeRoutingMarks(entry).map(mark => mark.key), ['user_already_knows', 'model_already_knows', 'retain_title_only'])
})
