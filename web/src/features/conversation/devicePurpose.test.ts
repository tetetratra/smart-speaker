import test from 'node:test'
import assert from 'node:assert/strict'
import { initialDevicePurpose, purposeScreen } from './devicePurpose.ts'

test('用途は画面に依存せず、明示設定を最優先する', () => {
  assert.equal(initialDevicePurpose('app', 'chat'), 'app')
  assert.equal(initialDevicePurpose('chat', 'live'), 'chat')
  assert.equal(initialDevicePurpose(null, 'chat'), 'chat')
  assert.equal(initialDevicePurpose(null, 'live'), 'app')
  assert.equal(initialDevicePurpose(null, 'settings', 'false'), 'chat')
  for (const screen of ['settings', 'memory', 'actions', 'history', 'usage', 'schedules', 'shell'] as const) {
    assert.equal(purposeScreen(screen,'app'),screen)
    assert.equal(purposeScreen(screen,'chat'),screen)
  }
  assert.equal(purposeScreen('live','chat'),'chat')
  assert.equal(purposeScreen('chat','app'),'live')
})
