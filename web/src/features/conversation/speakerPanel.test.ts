import assert from 'node:assert/strict'
import test from 'node:test'
import { initialSessionState, sessionReducer, type SessionState } from './sessionReducer.ts'
import { speakerPanelState } from './speakerPanel.ts'

test('音声パネルは接続状態と既存の発話だけを表示する', () => {
  const initial = initialSessionState()
  assert.deepEqual(speakerPanelState(initial, undefined, 'light'), { text: '', utterance: '', mode: 'off', theme: 'light', events: [], expiresAt: undefined })
  const session = {
    ...initial,
    connection: 'online' as const,
    displays: [{ name: '端末', self: true, active: true }],
    utterance: { text: '明日の予定は？' },
    speech: { text: '確認するね。', generationId: 1, segmentId: 'test' },
  }
  assert.deepEqual(speakerPanelState(session, { required: true, awake: false }, 'dark'), {
    text: '確認するね。', utterance: '明日の予定は？', mode: 'dozing', theme: 'dark', events: [], expiresAt: undefined,
  })
})

const now = Date.UTC(2026, 11, 27, 0, 0, 8)
const record = (id: string, timestamp: number, changes: Record<string, unknown> = {}) => ({
  id, title: id, role: 'tool', source: 'fixture', text: '本文は表示しない',
  created_at: new Date(timestamp).toISOString(), user_already_knows: false, ...changes,
})
const message = (state: SessionState, at: number, message: unknown) => sessionReducer(state, { type: 'message', message, receivedAt: at })
const records = (state: SessionState, at: number, ...records: unknown[]) => message(state, at, { type: 'conversation_records', records })
const expiry = (state: SessionState, at: number) => sessionReducer(state, { type: 'bubble_timeout', bubble: state, receivedAt: at })

test('ユーザー向けイベントだけを時刻順に最新3件、本文なしで返し発話と重複させない', () => {
  const state = records(initialSessionState(), now,
    record('最新ツール', now-100), record('非表示', now, { user_already_knows: true }),
    record('不明', now, { user_already_knows: undefined }), record('背景通知', now-500, { role: 'background' }),
    record('古い', now-10_000), record('失敗', now-200, { error: 'エラー本文' }),
    record('ユーザー発話', now, { role: 'user' }), record('AI発話', now, { role: 'agent' }),
    record('AI応答', now, { role: 'agent_reply' }), record('空の見出し', now, { title: '' }))
  assert.deepEqual(speakerPanelState(state, undefined, 'light').events, [
    { id: '背景通知', title: '背景通知', tone: 'background' },
    { id: '失敗', title: '失敗', tone: 'failed' },
    { id: '最新ツール', title: '最新ツール', tone: 'tool' },
  ])
  assert.equal(state.bubbleExpiresAt, now + 2900)
})

test('単独イベントは最新の発生時刻から3秒でまとめて消える。遅着・再送では延長しない', () => {
  const first = record('最初', now)
  const second = record('次', now+1000)
  let state = records(initialSessionState(), now, first)
  assert.equal(state.bubbleExpiresAt, now+3000)
  state = records(state, now+1000, second)
  assert.equal(state.bubbleExpiresAt, now+4000)
  state = records(state, now+2000, first, second, record('異常な未来', now+60_000), record('遅着', now-4000))
  assert.equal(state.bubbleExpiresAt, now+4000)
  assert.equal(state.bubbleEvents.length, 2)
  assert.equal(expiry(state, now+4000).records.size, 4)
  state = expiry(state, now+4000)
  assert.deepEqual(state.bubbleEvents, [])
  assert.equal(records(state, now+4001, first, second).bubbleEvents.length, 0)
  assert.equal(records(initialSessionState(), now+4001, first, second).bubbleEvents.length, 0)
})

test('発話・応答待ちのイベントは残り、再生終了から3秒で発話と同時に消える', () => {
  let state = message(initialSessionState(), now, {type:'user_utterance',text:'質問',generation_id:1})
  assert.equal(state.bubbleExpiresAt, now+30_000)
  state = records(state, now+1000, record('検索', now+1000))
  assert.equal(state.bubbleExpiresAt, now+30_000)
  state = message(state, now+5000, {type:'playback_progress',text:'回答',generation_id:2,segment_id:'a'})
  assert.equal(state.bubbleExpiresAt, undefined)
  assert.equal(state.bubbleEvents.length, 1)
  state = records(state, now+8000, record('表示', now+8000))
  assert.equal(state.bubbleExpiresAt, undefined)
  state = message(state, now+12000, {type:'playback_progress',generation_id:2,end:true})
  assert.equal(state.bubbleExpiresAt, now+15000)
  assert.equal(state.bubbleEvents.length, 2)
  state = expiry(state, now+15000)
  assert.deepEqual(speakerPanelState(state, undefined, 'light'), { text:'',utterance:'',mode:'off',theme:'light',events:[],expiresAt:undefined })
  assert.equal(state.records.size, 2)
})

test('応答待ち30秒はイベントの追加で延びず、タイマー遅延時にも古い発話を復活させない', () => {
  let state = message(initialSessionState(), now, {type:'user_utterance',text:'質問',generation_id:1})
  state = records(state, now+29_000, record('処理', now+29_000))
  assert.equal(state.bubbleExpiresAt, now+30_000)
  state = records(state, now+30_001, record('別イベント', now+30_001))
  assert.equal(state.utterance, undefined)
  assert.deepEqual(state.bubbleEvents.map(event=>event.id), ['別イベント'])
  assert.equal(state.bubbleExpiresAt, now+33_001)
})
