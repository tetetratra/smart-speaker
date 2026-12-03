import assert from 'node:assert/strict'
import test from 'node:test'
import type { ConversationRecord } from '../conversation/protocol.ts'
import { mergeRecords, pendingInput, timelineItems } from './timeline.ts'

let clock = 0
const record = (overrides: Partial<ConversationRecord>): ConversationRecord => ({
  id: `r${++clock}`, role: 'user', text: '', source: 'chat', created_at: new Date(Date.UTC(2026, 11, 3, 0, 0, clock)).toISOString(), ...overrides,
})

test('チャットと音声のやりとりを時刻順に並べ、入力と返答を見分ける', () => {
  const chatInput = record({ text: '明日の予定は？' })
  const chatAnswer = record({ role: 'agent', text: '**予定はありません**' })
  const voiceInput = record({ source: 'realtime', text: 'おはよう', generation_id: 3 })
  const items = timelineItems([chatAnswer, voiceInput, chatInput].reverse())
  assert.deepEqual(items.map(item => item.kind === 'input' || item.kind === 'answer' ? [item.kind, item.text, item.voice] : item.kind), [
    ['input', '明日の予定は？', false],
    ['answer', '**予定はありません**', false],
    ['input', 'おはよう', true],
  ])
})

test('スピーカーの読み上げは、同じ世代で続く区間を1つの本文にまとめる', () => {
  const items = timelineItems([
    record({ role: 'agent', source: 'realtime', text: '明日は', generation_id: 4 }),
    record({ role: 'agent', source: 'realtime', text: '晴れだよ。', generation_id: 4 }),
    record({ role: 'agent', source: 'realtime', text: '別の話。', generation_id: 5 }),
  ])
  assert.deepEqual(items.map(item => item.kind === 'answer' ? item.text : item.kind), ['明日は晴れだよ。', '別の話。'])
})

test('ツールは折りたたみの行に、ホワイトボードに書いた内容はその後ろのカードにし、内部向けの記録は出さない', () => {
  const items = timelineItems([
    record({ role: 'tool', source: 'set_whiteboard', call_id: 'c1', output: JSON.stringify({ content: 'ゴミ出し' }) }),
    record({ role: 'background', source: 'claude_code', text: '終わりました' }),
    record({ role: 'system', source: 'realtime_session', text: '[音声AIの会話セッションを開始]' }),
    record({ role: 'background', source: 'brain', text: '## 要点' }),
  ])
  assert.deepEqual(items.map(item => item.kind === 'board' ? ['board', item.content] : item.kind === 'history' ? ['history', item.entry.name] : item.kind), [
    ['history', 'set_whiteboard'], ['board', 'ゴミ出し'], ['history', 'claude_code'],
  ])
})

test('最後のチャットの入力に返答がなければ、その入力を待っている', () => {
  const first = record({ text: '1つ目' })
  const answer = record({ role: 'agent', text: '答え' })
  const second = record({ text: '2つ目' })
  const voice = record({ role: 'agent', source: 'realtime', text: '音声の返答' })
  assert.equal(pendingInput([first]), first.id)
  assert.equal(pendingInput([first, answer]), undefined)
  assert.equal(pendingInput([second, answer, first, voice]), second.id)
  assert.equal(pendingInput([]), undefined)
})

test('同じ ID の記録は重複させずに足す', () => {
  const a = record({ text: 'a' })
  const merged = mergeRecords(mergeRecords(new Map(), [a]), [{ ...a, text: 'a2' }, record({ text: 'b' })])
  assert.deepEqual([...merged.values()].map(r => r.text), ['a2', 'b'])
})
