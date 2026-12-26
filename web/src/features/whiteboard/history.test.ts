import assert from 'node:assert/strict'
import test from 'node:test'
import { conversationEvents, entryTone, historyEntries } from './history.ts'
import type { ConversationRecord } from '../conversation/protocol.ts'

const record = (id: string, overrides: Partial<ConversationRecord> = {}): ConversationRecord => ({
  id, role: 'tool', text: '', source: 'realtime', created_at: '2026-11-11T00:00:00.000Z', ...overrides,
})

test('受信順によらず CreatedAt の順番で表示する', () => {
  const entries = historyEntries([
    record('child', { created_at: '2026-11-11T00:00:00.123000001Z' }),
    record('parent', { created_at: '2026-11-11T09:00:00.123000002+09:00' }),
  ])
  assert.deepEqual(conversationEvents(entries).map(event => event.id), ['child', 'parent'])
})

test('ツールも通知も Text を加工せず一行に表示し、共通の error で失敗を示す', () => {
  const text = 'set_whiteboard: {"content":"会議\\n買い物"} → {}'
  const entries = historyEntries([
    record('tool-a', { source: 'set_whiteboard', title: 'メモ', text }),
    record('tool-b', { source: 'web_search', error: '失敗' }),
  ])
  assert.deepEqual(entries.map(entryTone), ['tool', 'failed'])
  const first = entries[0]
  assert.ok(first.kind === 'inbound' && first.title === 'メモ' && first.text === text)
  assert.deepEqual(conversationEvents(entries).map(event => event.id), ['tool-a', 'tool-b'])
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

test('発話も発行元が決めた見出しだけを使う', () => {
  const entries = historyEntries([
    record('first', { role: 'agent', title: '会話AI: こんにちは' }),
    record('second', { role: 'agent', title: '頭脳AI: 明日の予定' }),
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
  assert.equal(image.created_at, text.created_at)
  assert.equal(image.user_already_knows, true)
  assert.equal(image.model_should_respond, false)
  assert.equal(text.text, 'この資料を説明して')
  assert.deepEqual(conversationEvents(entries).map(event => event.entry.id), ['image', 'text'])
})

test('頭脳AIの返答と実際の発話をRoleだけで区別し、失敗は先に判定する', () => {
  const entries = historyEntries([
    record('reply', { role: 'agent_reply', source: 'brain' }),
    record('speech', { role: 'agent', source: 'realtime' }),
    record('notice', { role: 'background', source: 'brain' }),
    record('failed', { role: 'agent_reply', error: '失敗' }),
  ])
  assert.deepEqual(entries.map(entryTone), ['agent_reply', 'agent', 'background', 'failed'])
})


test('頭脳AIの難易度は見出しに表示し、Sourceの表示はbrainのままにする', () => {
  const entries = historyEntries(['low', 'medium', 'high'].map(tier =>
    record(tier, { role: 'agent_reply', source: 'brain', title: `brain (${tier})` })))
  assert.deepEqual(entries.map(entry => [entry.name, entry.title]), [
    ['brain', 'brain (low)'], ['brain', 'brain (medium)'], ['brain', 'brain (high)'],
  ])
})
