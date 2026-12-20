import test from 'node:test'
import assert from 'node:assert/strict'
import { activeRoutingMarks } from './routing.ts'

test('有効な印だけを会話AI・頭脳AI・ホワイトボードの順に出す', () => {
  assert.deepEqual(activeRoutingMarks(undefined), [])
  assert.deepEqual(activeRoutingMarks({ realtime_context: false, brain_response: false, whiteboard: false }), [])
  assert.deepEqual(activeRoutingMarks({ realtime_context: true, brain_response: false, whiteboard: true }).map(mark => mark.key), ['realtime_context', 'whiteboard'])
  assert.deepEqual(activeRoutingMarks({ realtime_context: true, brain_response: true, whiteboard: true }).map(mark => mark.key), ['realtime_context', 'brain_response', 'whiteboard'])
})
