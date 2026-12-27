import test from 'node:test'
import assert from 'node:assert/strict'
import { screenFromLocation, screenURL } from './routes.ts'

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

test('旧画面に既存ナビゲーションから移動できる。専用ホワイトボード画面は廃止', () => {
  assert.equal(screenFromLocation('?ui=legacy', '/'), 'legacy')
  assert.equal(screenURL('legacy', '?ui=settings'), '/?ui=legacy')
  assert.equal(screenURL('live', '?ui=legacy'), '/')
  assert.equal(screenFromLocation('', '/whiteboard'), 'live')
  assert.equal(screenFromLocation('?ui=whiteboard', '/'), 'live')
})

test('チャットは /chat で直接開け、既存画面から遷移できる', () => {
  assert.equal(screenFromLocation('', '/chat'), 'chat')
  assert.equal(screenFromLocation('?ui=chat', '/'), 'chat')
  assert.equal(screenURL('chat', '?ui=settings&debug=1'), '/chat?debug=1')
  assert.equal(screenURL('chat', ''), '/chat')
  assert.equal(screenURL('settings', ''), '/?ui=settings')
})
