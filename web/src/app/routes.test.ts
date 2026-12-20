import test from 'node:test'
import assert from 'node:assert/strict'
import { screenFromLocation, screenFromMessage, screenURL } from './routes.ts'

const navigationRecord = (screen: string) => ({
  role: 'tool', source: 'navigate_screen', output: JSON.stringify({ screen, requested: true }),
})

test('画面切替ツールの成功結果から、最後に依頼された画面を選ぶ', () => {
  for (const screen of ['live', 'scenes', 'memory', 'schedules', 'actions', 'settings']) {
    assert.equal(screenFromMessage({ type: 'conversation_records', records: [navigationRecord(screen)] }), screen)
  }
  assert.equal(screenFromMessage({ type: 'conversation_records', records: [navigationRecord('scenes'), navigationRecord('live')] }), 'live')
})

test('失敗・別のツール・不正な結果では画面を切り替えない', () => {
  for (const record of [
    null, {}, navigationRecord('unknown'), navigationRecord('participants'), navigationRecord('https://example.com'),
    { ...navigationRecord('scenes'), error: '失敗' },
    { ...navigationRecord('scenes'), role: 'background' },
    { ...navigationRecord('scenes'), source: 'set_whiteboard' },
    { ...navigationRecord('scenes'), output: '{' },
    { ...navigationRecord('scenes'), output: 'null' },
    { ...navigationRecord('scenes'), output: '{"screen":"scenes"}' },
    { ...navigationRecord('scenes'), output: '{"screen":"scenes","requested":true,"error":"失敗"}' },
  ]) {
    assert.equal(screenFromMessage({ type: 'conversation_records', records: [record] }), undefined)
  }
  for (const message of [null, '', {}, { type: 'conversation_records', records: {} }, { type: 'other', records: [navigationRecord('scenes')] }]) {
    assert.equal(screenFromMessage(message), undefined)
  }
})

test('?ui= の値から画面を決める', () => {
  assert.equal(screenFromLocation('?ui=memory', '/'), 'memory')
  assert.equal(screenFromLocation('?ui=scenes', '/'), 'scenes')
  assert.equal(screenFromLocation('?ui=schedules', '/'), 'schedules')
  assert.equal(screenFromLocation('?ui=settings', '/'), 'settings')
  assert.equal(screenFromLocation('?ui=history', '/'), 'history')
  assert.equal(screenFromLocation('?ui=shell', '/'), 'shell')
  assert.equal(screenFromLocation('?ui=participants', '/'), 'live')
  assert.equal(screenFromLocation('', '/'), 'live')
  assert.equal(screenFromLocation('?ui=actions', '/'), 'actions')
  assert.equal(screenFromLocation('?ui=unknown', '/'), 'live')
})

test('古いパスで開いた場合も受け付ける', () => {
  assert.equal(screenFromLocation('', '/schedules/'), 'schedules')
  assert.equal(screenFromLocation('?ui=unknown', '/memory'), 'memory')
})

test('画面の URL を作るとき ui 以外のクエリを残す', () => {
  assert.equal(screenURL('actions', ''), '/?ui=actions')
  assert.equal(screenURL('history', ''), '/?ui=history')
  assert.equal(screenURL('shell', ''), '/?ui=shell')
  assert.equal(screenURL('memory', ''), '/?ui=memory')
  assert.equal(screenURL('memory', '?debug=1&ui=schedules'), '/?debug=1&ui=memory')
  assert.equal(screenURL('live', '?ui=schedules'), '/')
  assert.equal(screenURL('live', '?debug=1&ui=schedules'), '/?debug=1')
})
