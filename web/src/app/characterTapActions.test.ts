import test from 'node:test'
import assert from 'node:assert/strict'
import { initialSessionState } from '../features/conversation/sessionReducer.ts'
import type { SessionState } from '../features/conversation/sessionReducer.ts'
import { characterTapActions } from './characterTapActions.ts'

test('音声担当のWeb端末だけがタップで自身を選択できる', () => {
  for (const source of ['local', 'extension', 'checking'] as const) {
    for (const connection of ['online', 'offline'] as const) {
      const calls: string[] = []
      const state: SessionState = { ...initialSessionState(), audioSource: source, connection,
        displays: [{ name: '自端末', self: true, active: false }] }
      const wakeMode = { mode: { required: true, awake: false }, canSave: true, error: '', pending: false,
        save: () => {}, wake: async () => { calls.push('wake') } }
      const { handleCharacterTap, canSelect, canWake } = characterTapActions(state, () => calls.push('connect'), name => calls.push(name), wakeMode)
      handleCharacterTap()
      assert.equal(canSelect, source === 'local' && connection === 'online')
      assert.equal(canWake, source === 'local')
      assert.deepEqual(calls, source !== 'local' ? [] : connection === 'online' ? ['自端末', 'wake'] : ['connect', 'wake'])
    }
  }
})
