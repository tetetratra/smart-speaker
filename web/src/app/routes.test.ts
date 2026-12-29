import test from 'node:test'
import assert from 'node:assert/strict'
import { screenFromLocation, screenURL, type Screen } from './routes.ts'

test('全画面はそれぞれのパスで直接開け、移動先も同じパスになる', () => {
  const cases: [Screen, string][] = [
    ['live', '/app'], ['chat', '/chat'], ['settings', '/settings'],
    ['history', '/history'], ['usage', '/usage'], ['memory', '/memory'],
    ['globalstate', '/global-states'], ['actions', '/actions'], ['schedules', '/schedules'], ['shell', '/shell'],
  ]
  for (const [screen, path] of cases) {
    assert.equal(screenFromLocation(path), screen)
    assert.equal(screenFromLocation(path + '/'), screen)
    assert.equal(screenURL(screen, ''), path)
  }
})

test('ルートや廃止した画面・未知のパスはアプリ画面へ戻る', () => {
  for (const path of ['/', '/legacy', '/whiteboard', '/scenes', '/chatty', '/settings-other']) {
    assert.equal(screenFromLocation(path), 'live')
  }
  assert.equal(screenURL('live', ''), '/app')
})

test('画面指定のuiは除き、絞り込みなどのクエリは残す', () => {
  assert.equal(screenURL('settings', '?ui=chat&debug=1'), '/settings?debug=1')
  assert.equal(screenURL('actions', '?tag=SwitchBot&ui=memory'), '/actions?tag=SwitchBot')
  assert.equal(screenURL('live', '?ui=settings'), '/app')
})
