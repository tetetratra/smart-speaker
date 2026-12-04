import test from 'node:test'
import assert from 'node:assert/strict'
import { isChatLocation, screenFromLocation, screenFromMessage, screenURL } from './routes.ts'

const navigationRecord = (screen: string) => ({
  role: 'tool', source: 'navigate_screen', output: JSON.stringify({ screen, requested: true }),
})

test('画面切替ツールの成功結果から、最後に依頼された画面を選ぶ', () => {
  for (const screen of ['live', 'scenes', 'memory', 'jobs', 'settings']) {
    assert.equal(screenFromMessage({ type: 'conversation_records', records: [navigationRecord(screen)] }), screen)
  }
  assert.equal(screenFromMessage({ type: 'conversation_records', records: [navigationRecord('scenes'), navigationRecord('live')] }), 'live')
})

test('失敗・別のツール・不正な結果では画面を切り替えない', () => {
  for (const record of [
    null, {}, navigationRecord('unknown'), navigationRecord('https://example.com'),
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
  assert.equal(screenFromLocation('?ui=jobs', '/'), 'jobs')
  assert.equal(screenFromLocation('?ui=settings', '/'), 'settings')
  assert.equal(screenFromLocation('', '/'), 'live')
  assert.equal(screenFromLocation('?ui=unknown', '/'), 'live')
})

test('古いパスで開いた場合も受け付ける', () => {
  assert.equal(screenFromLocation('', '/jobs/'), 'jobs')
  assert.equal(screenFromLocation('?ui=unknown', '/memory'), 'memory')
})

test('画面の URL を作るとき ui 以外のクエリを残す', () => {
  assert.equal(screenURL('memory', ''), '/?ui=memory')
  assert.equal(screenURL('memory', '?debug=1&ui=jobs'), '/?debug=1&ui=memory')
  assert.equal(screenURL('live', '?ui=jobs'), '/')
  assert.equal(screenURL('live', '?debug=1&ui=jobs'), '/?debug=1')
})

test('?ui=chat のときだけチャット画面を開く', () => {
  assert.equal(isChatLocation('?ui=chat'), true)
  assert.equal(isChatLocation('?ui=chat&debug=1'), true)
  assert.equal(isChatLocation(''), false)
  assert.equal(isChatLocation('?ui=settings'), false)
})
