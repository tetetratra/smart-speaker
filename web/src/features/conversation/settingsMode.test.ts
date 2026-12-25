import { test } from 'node:test'
import assert from 'node:assert/strict'
import { initialSessionState } from './sessionReducer.ts'
import { settingsMode } from './settingsMode.ts'

test('設定と家アイコンの色を未接続・非選択・受付状態の順で決める', () => {
  const state = initialSessionState()
  assert.equal(settingsMode(state), 'off')
  state.connection = 'online'
  assert.equal(settingsMode(state), 'inactive')
  state.displays = [{ name: 'Chrome', active: true, self: true }]
  assert.equal(settingsMode(state), 'normal')
  state.vadWaiting = true
  assert.equal(settingsMode(state, { required: false, awake: false }), 'vad-waiting')
  assert.equal(settingsMode(state, { required: true, awake: true }), 'awake')
  assert.equal(settingsMode(state, { required: true, awake: false }), 'dozing')
})
