import test from 'node:test'
import assert from 'node:assert/strict'
import { audioPreferenceOnEntry, initialAudioPreference } from './audioPreference.ts'

test('アプリ・チャットの入口でのみ自動変更し、他画面では設定を維持する', () => {
  assert.equal(audioPreferenceOnEntry('live'), true)
  assert.equal(audioPreferenceOnEntry('chat'), false)
  for (const screen of ['settings', 'memory', 'actions', 'history', 'usage', 'schedules', 'shell'] as const) {
    assert.equal(audioPreferenceOnEntry(screen), undefined)
    assert.equal(initialAudioPreference('true', screen), true)
    assert.equal(initialAudioPreference('false', screen), false)
    assert.equal(initialAudioPreference(null, screen), false)
  }
  assert.equal(initialAudioPreference('false', 'live'), true)
  assert.equal(initialAudioPreference('true', 'chat'), false)
})

test('他タブの画面移動で端末既定値が変わっても、このタブの設定を優先する', () => {
  assert.equal(initialAudioPreference('false', 'settings', 'true'), true)
  assert.equal(initialAudioPreference('true', 'settings', 'false'), false)
  assert.equal(initialAudioPreference('true', 'chat', 'true'), false)
  assert.equal(initialAudioPreference('false', 'live', 'false'), true)
})
