import test from 'node:test'
import assert from 'node:assert/strict'
import { initialDevicePurpose, purposeScreen, devicePurposeKey, subscribeDevicePurpose } from './devicePurpose.ts'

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

test('同じ保存領域の用途変更だけを購読し、最新値を読み直す', () => {
  let current = 'app'
  const storage = { getItem: (key: string) => key === devicePurposeKey ? current : null }
  const target = new EventTarget()
  const seen: string[] = []
  const stop = subscribeDevicePurpose(storage, target as unknown as Window, value => seen.push(value))
  const notify = (key: string, area: unknown, staleValue: string) => {
    target.dispatchEvent(Object.assign(new Event('storage'), { key, storageArea: area, newValue: staleValue }))
  }
  current = 'chat'
  notify('other', storage, 'chat')
  notify(devicePurposeKey, {}, 'chat')
  assert.deepEqual(seen, ['app'])
  notify(devicePurposeKey, storage, 'app')
  assert.deepEqual(seen, ['app', 'chat'])
  current = 'invalid'
  notify(devicePurposeKey, storage, 'invalid')
  assert.deepEqual(seen, ['app', 'chat'])
  stop()
  current = 'app'
  notify(devicePurposeKey, storage, 'app')
  assert.deepEqual(seen, ['app', 'chat'])
})
