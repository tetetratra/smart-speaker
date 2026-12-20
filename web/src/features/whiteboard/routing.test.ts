import test from 'node:test'
import assert from 'node:assert/strict'
import { activeRoutingMarks } from './routing.ts'

test('有効な印だけを会話AI・頭脳AI・ホワイトボードの順に出す', () => {
  assert.deepEqual(activeRoutingMarks({ role: 'user_post' }), [])
  assert.deepEqual(activeRoutingMarks({ role: 'user_post', realtime_context: false, model_should_respond: false, user_already_knows: true }), [])
  assert.deepEqual(activeRoutingMarks({ role: 'user_post', realtime_context: true, model_should_respond: false, user_already_knows: false }).map(mark => mark.key), ['realtime_context', 'user_already_knows'])
  assert.deepEqual(activeRoutingMarks({ role: 'user_post', realtime_context: false, model_should_respond: true, user_already_knows: false }).map(mark => mark.key), ['model_should_respond', 'user_already_knows'])
  assert.deepEqual(activeRoutingMarks({ role: 'user', user_already_knows: false }), [])
})
