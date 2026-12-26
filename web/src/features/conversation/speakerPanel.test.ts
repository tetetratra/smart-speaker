import assert from 'node:assert/strict'
import test from 'node:test'
import { initialSessionState } from './sessionReducer.ts'
import { panelEvents, panelEventLifetimeMs, speakerPanelState, visiblePanelEvents } from './speakerPanel.ts'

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
  const now = Date.UTC(2026, 11, 27, 0, 0, 8)
  const expiresAt = (order: number) => Date.UTC(2026, 11, 27, 0, 0, order) + panelEventLifetimeMs
  const expected = [
    { id: '背景通知', title: '背景通知', tone: 'background', expiresAt: expiresAt(5) },
    { id: '失敗', title: '失敗', tone: 'failed', expiresAt: expiresAt(6) },
    { id: '最新ツール', title: '最新ツール', tone: 'tool', expiresAt: expiresAt(7) },
  ]
  assert.deepEqual(panelEvents(records, now), expected)
  assert.deepEqual(speakerPanelState({ ...initialSessionState(), records }, undefined, 'light', now).events, expected)
  assert.deepEqual(panelEvents(records, expiresAt(5)), expected.slice(1))
  assert.deepEqual(panelEvents(records, expiresAt(7)), [])
  // 同じ記録が再接続/重複受信で新しいMapに入っても、期限切れを復活させない。
  assert.deepEqual(panelEvents(new Map(records), expiresAt(7)), [])
})


test('イベントの期限は作成時刻から10秒、遅着・再送・未来時刻で延長しない', () => {
  const now = Date.UTC(2026, 11, 27, 0, 1, 0)
  const make = (id: string, when: number) => ({
    id, title: id, role: 'tool', source: 'fixture', created_at: new Date(when).toISOString(), user_already_knows: false,
  })
  const fresh = make('表示', now - 2000)
  const late = make('遅れて到着', now - panelEventLifetimeMs)
  const future = make('異常な未来日時', now + 60_000)
  const list = new Map([fresh, late, future].map(record => [record.id, record]))
  const expected = [{ id: fresh.id, title: fresh.title, tone: 'tool', expiresAt: now + 8000 }]
  assert.deepEqual(panelEvents(list, now), expected)
  assert.deepEqual(panelEvents(new Map(list), now + 7999), expected)
  assert.deepEqual(panelEvents(new Map(list), now + 8000), [])
  // 拡張の古いsnapshotや繰り返し受信した状態も、描画時刻で同じように失効させる。
  assert.deepEqual(visiblePanelEvents(expected, now + 7999), expected)
  assert.deepEqual(visiblePanelEvents(expected, now + 8000), [])
  assert.deepEqual(visiblePanelEvents([{...expected[0], expiresAt: NaN}], now), [])
})
