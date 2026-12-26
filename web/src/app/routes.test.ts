import test from 'node:test'
import assert from 'node:assert/strict'
import { isWhiteboardPath, screenFromLocation, screenFromMessage, screenURL } from './routes.ts'

test('画面切替は既存WebSocketのメッセージで受け付ける', () => {
  for (const screen of ['live', 'memory', 'schedules', 'actions', 'settings']) {
    assert.equal(screenFromMessage({ type: 'screen_navigation', screen }), screen)
  }
})

test('履歴・不正な切替先は画面を切り替えない', () => {
  const records = [{ role: 'tool', source: 'navigate_screen', output: '{"screen":"scenes","requested":true}' }]
  for (const message of [null, '', {}, { type: 'conversation_records', records },
    { type: 'screen_navigation', screen: 'https://example.com' }, { type: 'screen_navigation', screen: 'scenes' }, { type: 'screen_navigation' }]) {
    assert.equal(screenFromMessage(message), undefined)
  }
})

test('?ui= の値から画面を決める', () => {
  assert.equal(screenFromLocation('?ui=memory', '/'), 'memory')
  assert.equal(screenFromLocation('?ui=scenes', '/'), 'live')
  assert.equal(screenFromLocation('', '/scenes'), 'live')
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

test('ホワイトボード専用画面はパスだけで開き、通常画面の切替先にはしない', () => {
  assert.equal(isWhiteboardPath('/whiteboard'), true)
  assert.equal(isWhiteboardPath('/whiteboard/'), true)
  for (const path of ['/', '/whiteboards', '/whiteboard/other', '/settings']) {
    assert.equal(isWhiteboardPath(path), false)
  }
  assert.equal(screenFromLocation('?ui=whiteboard', '/'), 'live')
  assert.equal(screenFromMessage({ type: 'screen_navigation', screen: 'whiteboard' }), undefined)
})
