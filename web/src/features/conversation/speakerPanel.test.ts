import assert from 'node:assert/strict'
import test from 'node:test'
import { initialSessionState } from './sessionReducer.ts'
import { speakerPanelState } from './speakerPanel.ts'

test('音声パネルは接続状態と既存の発話だけを表示する', () => {
  const initial = initialSessionState()
  assert.deepEqual(speakerPanelState(initial, undefined, 'light'), { text: '', utterance: '', mode: 'off', theme: 'light' })
  const session = {
    ...initial,
    connection: 'online' as const,
    displays: [{ name: '端末', self: true, active: true }],
    utterance: { text: '明日の予定は？' },
    speech: { text: '確認するね。', generationId: 1, segmentId: 'test' },
  }
  assert.deepEqual(speakerPanelState(session, { required: true, awake: false }, 'dark'), {
    text: '確認するね。', utterance: '明日の予定は？', mode: 'dozing', theme: 'dark',
  })
})
