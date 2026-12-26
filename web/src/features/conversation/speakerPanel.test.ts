import assert from 'node:assert/strict'
import test from 'node:test'
import { initialSessionState } from './sessionReducer.ts'
import { panelEvents, speakerPanelState } from './speakerPanel.ts'

test('音声パネルは接続状態と既存の発話だけを表示する', () => {
  const initial = initialSessionState()
  assert.deepEqual(speakerPanelState(initial, undefined, 'light'), { text: '', utterance: '', mode: 'off', theme: 'light', events: [] })
  const session = {
    ...initial,
    connection: 'online' as const,
    displays: [{ name: '端末', self: true, active: true }],
    utterance: { text: '明日の予定は？' },
    speech: { text: '確認するね。', generationId: 1, segmentId: 'test' },
  }
  assert.deepEqual(speakerPanelState(session, { required: true, awake: false }, 'dark'), {
    text: '確認するね。', utterance: '明日の予定は？', mode: 'dozing', theme: 'dark', events: [],
  })
})


test('ユーザー向けイベントだけを時刻順に最新3件、本文なしで返し発話と重複させない', () => {
  const make = (id: string, order: number, changes: Record<string, unknown> = {}) => ({
    id, title: id, role: 'tool', source: 'fixture', text: '本文は表示しない',
    created_at: `2026-12-27T00:00:0${order}Z`, user_already_knows: false, ...changes,
  })
  const records = new Map([
    make('最新ツール', 7), make('非表示', 9, { user_already_knows: true }),
    make('不明', 8, { user_already_knows: undefined }), make('背景通知', 5, { role: 'background' }),
    make('古い', 1), make('失敗', 6, { error: 'エラー本文' }),
    make('ユーザー発話', 9, { role: 'user' }), make('AI発話', 9, { role: 'agent' }),
    make('AI応答', 9, { role: 'agent_reply' }), make('空の見出し', 9, { title: '' }),
  ].map(record => [record.id, record]))
  const expected = [
    { id: '背景通知', title: '背景通知', tone: 'background' },
    { id: '失敗', title: '失敗', tone: 'failed' },
    { id: '最新ツール', title: '最新ツール', tone: 'tool' },
  ]
  assert.deepEqual(panelEvents(records), expected)
  assert.equal(panelEvents(records), panelEvents(records))
  assert.deepEqual(speakerPanelState({ ...initialSessionState(), records }, undefined, 'light').events, expected)
})
