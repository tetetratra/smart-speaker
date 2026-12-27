import { test } from 'node:test'
import assert from 'node:assert/strict'
import { decideAudioSource, readAnnouncement } from './extensionAudio.ts'

test('既存拡張・拡張なし・別接続先は従来通り音声接続する', () => {
  assert.equal(readAnnouncement(undefined, 10), 'unavailable')
  assert.equal(readAnnouncement({ theme: 'light' }, 10), 'unavailable')
  assert.equal(readAnnouncement({ speakerProtocol: '1', speakerSnapshot: 'done' }, 10), 'unavailable')
  assert.equal(decideAudioSource(undefined, 'unavailable', 10).source, 'local')
})

test('同じChromeの拡張を判定してから音声接続し、判定が長引いても固定期限で通常に戻る', () => {
  assert.equal(readAnnouncement({ speakerProtocol: '1', speakerSnapshot: 'pending' }, 10), 'pending')
  assert.deepEqual(decideAudioSource(undefined, 'pending', 10), { source: 'checking', deadline: 5010 })
  const checking = decideAudioSource(undefined, 'pending', 10)
  assert.deepEqual(decideAudioSource(checking, 'pending', 3000), checking)
  assert.equal(decideAudioSource(checking, 'pending', 5010).source, 'local')
  assert.equal(decideAudioSource(checking, 'ready', 1000).source, 'extension')
  assert.equal(decideAudioSource(checking, 'unavailable', 1000).source, 'local')
})

test('拡張の切断、状態の期限切れ、再試行と復帰を区別し、マイクを開始停止し続けない', () => {
  const data = { speakerProtocol: '1', speakerSnapshot: 'done', speakerVoice: 'ready', speakerVoiceUntil: '8000' }
  assert.equal(readAnnouncement(data, 7999), 'ready')
  assert.equal(readAnnouncement(data, 8000), 'pending')
  assert.equal(readAnnouncement(data, 8000, true), 'ready', '背景タブのタイマー抑制では再取得しない')
  const extension = decideAudioSource(undefined, 'ready', 7999)
  assert.equal(extension.source, 'extension')
  const checking = decideAudioSource(extension, 'pending', 8000)
  assert.equal(checking.source, 'checking')
  const local = decideAudioSource(checking, 'pending', 13000)
  assert.equal(local.source, 'local')
  assert.equal(decideAudioSource(local, 'pending', 14000).source, 'local')
  assert.equal(decideAudioSource(local, 'ready', 15000).source, 'extension')
  assert.equal(decideAudioSource(extension, 'unavailable', 8000).source, 'local')
})

test('表示専用は拡張の起動・停止に関係なく音声接続を開始しない', async () => {
  const { requestedAudioSource } = await import('./extensionAudio.ts')
  for (const source of ['local', 'checking', 'extension'] as const) {
    assert.equal(requestedAudioSource(source, false), 'disabled')
    assert.equal(requestedAudioSource(source, true), source)
  }
})
