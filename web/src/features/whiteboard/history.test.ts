import assert from 'node:assert/strict'
import test from 'node:test'
import { conversationEvents, entryTone, historyEntries, whiteboardEvents, type HistoryEntry } from './history.ts'
import type { ConversationRecord } from '../conversation/protocol.ts'

const tool = (id: string, overrides: Record<string, unknown> = {}): HistoryEntry => ({
  kind: 'tool', id, role: 'tool', call_id: id, name: 'set_whiteboard', arguments: JSON.stringify({ content: `本文${id}` }),
  output: '{}',
  started_at: '2026-11-11T00:00:00.000Z', ...overrides,
} as HistoryEntry)

test('同時刻の呼び出しも、それぞれの履歴の直後に本文を表示する', () => {
  assert.deepEqual(whiteboardEvents([tool('a'), tool('b')]).map(event => event.id), [
    'tool-a', 'board-a', 'tool-b', 'board-b',
  ])
})

test('再描画で本文が重複しない', () => {
  const entries = [tool('a')]
  const first = whiteboardEvents(entries)
  assert.deepEqual(whiteboardEvents(entries), first)
  assert.equal(first.filter(event => event.kind === 'board').length, 1)
  assert.equal(entries.length, 1)
})

test('失敗・他ツール・不正な引数・空本文からは本文を表示しない', () => {
  const entries = [
    tool('failed', { error: '失敗' }), tool('other', { name: 'web_search' }),
    tool('invalid', { arguments: '{' }), tool('null', { arguments: 'null' }),
    tool('empty', { arguments: '{"content":"  "}' }),
    tool('missing', { arguments: '{}' }), tool('number', { arguments: '{"content":1}' }),
    { kind: 'inbound', id: 'inbound', role: 'system', source: '外部', name: '外部', text: '通知', started_at: '2026-11-11T00:00:00Z' } as HistoryEntry,
  ]
  assert.equal(whiteboardEvents(entries).length, entries.length)
  assert.ok(whiteboardEvents(entries).every(event => event.kind === 'history'))
})

test('記録の受信順によらず時刻順に表示する', () => {
  assert.deepEqual(whiteboardEvents([tool('new', { started_at: '2026-11-11T00:01:00Z' }), tool('old')]).map(event => event.id), [
    'tool-old', 'board-old', 'tool-new', 'board-new',
  ])
})

const record = (id: string, overrides: Partial<ConversationRecord> = {}): ConversationRecord => ({
  id, role: 'tool', text: '', source: 'realtime', created_at: '2026-11-11T00:00:00.000Z', ...overrides,
})

test('子の結果が先に届いてもアクションを呼び出し順に1件ずつ表示する', () => {
  const entries = historyEntries([
    record('child', { source: 'child', started_at: '2026-11-11T00:00:00.123000002Z' }),
    record('parent', { source: 'parent', started_at: '2026-11-11T09:00:00.123000001+09:00' }),
    record('next', { source: 'next', started_at: '2026-11-11T00:00:00.12301Z' }),
  ])
  const events = whiteboardEvents(entries)
  assert.deepEqual(events.map(event => event.kind === 'history' && event.entry.name), ['parent', 'child', 'next'])
  assert.equal(historyEntries([record('old')])[0].started_at, '2026-11-11T00:00:00.000Z')
})

test('ツールの記録は呼び出しと結果を1件で持ち、記録の error で成功・失敗を決める', () => {
  const records = [
    record('tool-a', { source: 'set_whiteboard', call_id: 'a', title: 'メモ', arguments: '{"content":"本文"}', output: '{"content":"本文"}' }),
    record('tool-b', { source: 'web_search', call_id: 'b', output: '{"error":"失敗"}', error: '失敗' }),
  ]
  const entries = historyEntries(records)
  assert.deepEqual(entries.map(entry => entry.kind === 'tool' && [entry.id, entryTone(entry)]), [
    ['tool-a', 'tool'], ['tool-b', 'failed'],
  ])
  const first = entries[0]
  assert.ok(first.kind === 'tool' && first.title === 'メモ' && first.arguments === '{"content":"本文"}' && first.output === '{"content":"本文"}')
  assert.deepEqual(whiteboardEvents(entries).map(event => event.id), ['tool-tool-a', 'board-tool-a', 'tool-tool-b'])
})

test('後から届いた結果や通知は差し込みとして出し、内部の識別名と発行元の見出しを別々に保持する', () => {
  const entries = historyEntries([
    record('search', { role: 'background', source: 'web_search', title: '天気', text: '検索結果' }),
    record('notice', { role: 'background', source: 'claude_code', title: 'READMEを直して', text: '通知' }),
  ])
  assert.deepEqual(entries.map(entry => [entry.kind, entry.name, entry.title]), [
    ['inbound', 'web_search', '天気'], ['inbound', 'claude_code', 'READMEを直して'],
  ])
})

test('発行元のタイトルを変更せず、旧記録の見出しも補完しない', () => {
  const entries = historyEntries([
    record('input', { role: 'user_post', source: 'http', sender: 'Dot', title: '通知元から', text: '質問' }),
    record('reply', { role: 'background', source: 'brain', recipient: 'Dot', title: '確認先宛て', text: '返答' }),
    record('voice', { role: 'background', source: 'brain', text: '音声側への返答' }),
  ])
  assert.deepEqual(entries.map(entry => [entry.name, entry.title]), [
    ['http', '通知元から'], ['brain', '確認先宛て'], ['brain', undefined],
  ])
})

test('色は Role で決め、error があれば Role によらず赤にする', () => {
  const entries = historyEntries([
    record('tool'),
    record('search', { role: 'background', text: '検索結果' }),
    record('remind', { role: 'system', text: '指示' }),
    record('job-failed', { role: 'system', text: '失敗', error: '例外' }),
    record('post', { role: 'user_post' }),
    record('post-failed', { role: 'user_post', error: '失敗' }),
    record('claude-failed', { role: 'background', text: '失敗', error: '中止' }),
  ])
  assert.deepEqual(entries.map(entryTone), ['tool', 'background', 'system', 'failed', 'user_post', 'failed', 'failed'])
})

test('会話履歴は全種類を色分けし、ホワイトボードの本文を別項目に展開しない', () => {
  const entries = historyEntries([
    record('user', { role: 'user', text: '質問' }),
    record('post', { role: 'user_post', source: 'text_input', text: '投稿' }),
    record('agent', { role: 'agent', text: '返答' }),
    record('board', { source: 'set_whiteboard', arguments: '{"content":"買い物メモ"}', output: '{}' }),
    record('system', { role: 'system', text: '通知' }),
  ])
  assert.deepEqual(entries.map(entryTone), ['user', 'user_post', 'agent', 'tool', 'system'])
  assert.deepEqual(conversationEvents(entries).map(event => event.id), ['tool-user', 'tool-post', 'tool-agent', 'tool-board', 'tool-system'])
  assert.equal(whiteboardEvents(entries).filter(event => event.kind === 'board').length, 1)
})

test('戻り値の本文によらず引数を表示し、前後の空白と改行を整える', () => {
  const content = '  \n  - 10:00 会議' + String.raw`\n` + '- 13:00 歯医者  '
  const events = whiteboardEvents([tool('a', {
    arguments: JSON.stringify({ content }), output: '{"content":"古い戻り値"}',
  })])
  assert.deepEqual(events.find(event => event.kind === 'board'), {
    id: 'board-a', kind: 'board', content: '- 10:00 会議\n- 13:00 歯医者',
  })
})

test('発話も発行元が決めた見出しだけを使う', () => {
  const entries = historyEntries([
    record('first', { role: 'agent', response_author: 'realtime', title: '会話AI: こんにちは' }),
    record('second', { role: 'agent', response_author: 'brain', title: '頭脳AI: 明日の予定' }),
    record('old', { role: 'agent' }),
    record('user', { role: 'user' }),
  ])
  assert.deepEqual(entries.map(entry => entry.title), ['会話AI: こんにちは', '頭脳AI: 明日の予定', undefined, undefined])
})

test('メディアの種類はタイトルや本文ではなく record.kind で判定し、フラグと時刻を保つ', () => {
  const media = { kind: 'media', mediaId: 'attachment-1', mediaType: 'image/png', sizeBytes: 42 } as const
  const entries = historyEntries([
    record('image', { role: 'user_post', title: '資料', record: media, user_already_knows: true, model_should_respond: false }),
    record('text', { role: 'user_post', title: '画像', record: { kind: 'text' }, text: 'この資料を説明して' }),
  ])

  assert.deepEqual(entries.map(entry => entry.kind), ['media', 'inbound'])
  const [image, text] = entries
  assert.ok(image.kind === 'media' && text.kind === 'inbound')
  assert.deepEqual(image.media, media)
  assert.equal(image.title, '資料')
  assert.equal(image.started_at, text.started_at)
  assert.equal(image.user_already_knows, true)
  assert.equal(image.model_should_respond, false)
  assert.equal(text.text, 'この資料を説明して')
  assert.deepEqual(conversationEvents(entries).map(event => event.entry.id), ['image', 'text'])
})
