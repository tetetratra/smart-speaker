import test from 'node:test'
import assert from 'node:assert/strict'
import { createAudioPlayer } from './audioPlayer.ts'

function setup() {
  const savedWindow = (globalThis as any).window
  const contexts: any[] = []
  class Context {
    state = 'running'; destination = {}; stream: any; closed = false
    gainNode = { gain: { value: 1 }, connect(_node: any) {}, disconnect() {} }
    sourceNode = { connect(_node: any) {}, disconnect() {} }
    constructor() { contexts.push(this) }
    createMediaStreamSource(stream: any) { this.stream = stream; return this.sourceNode }
    createGain() { return this.gainNode }
    async resume() {}
    async close() { this.closed = true }
  }
  ;(globalThis as any).window = { AudioContext: Context }
  return { contexts, restore() { (globalThis as any).window = savedWindow } }
}

test('WebRTC音声をWeb Audioで再生し、音量を変え、閉じたら解放する', () => {
  const { contexts, restore } = setup()
  const player = createAudioPlayer(1.5)
  const stream = {} as MediaStream
  try {
    player.attach(stream)
    assert.equal(contexts.length, 1)
    assert.equal(contexts[0].stream, stream)
    assert.equal(contexts[0].gainNode.gain.value, 1.5)
    player.volume(0.3)
    assert.equal(contexts[0].gainNode.gain.value, 0.3)
    player.volume(9)
    assert.equal(contexts[0].gainNode.gain.value, 1.5)
    player.volume(Number.NaN)
    assert.equal(contexts[0].gainNode.gain.value, 1.5)
    player.close()
    assert.equal(contexts[0].closed, true)
    player.attach(stream)
    assert.equal(contexts.length, 1)
  } finally { player.close(); restore() }
})

test('作る前に受け取った音量で再生を始める', () => {
  const { contexts, restore } = setup()
  const player = createAudioPlayer(0.6)
  try {
    player.attach({} as MediaStream)
    assert.equal(contexts[0].gainNode.gain.value, 0.6)
  } finally { player.close(); restore() }
})

test('診断は出力時計とAudioContextの状態、現在の音量を読み取るだけ', () => {
  const { contexts, restore } = setup()
  const player = createAudioPlayer(0.6)
  try {
    assert.deepEqual(player.status(), { mode: 'web_audio', context: 'none', volume: 0.6, currentTime: undefined })
    player.attach({} as MediaStream)
    contexts[0].currentTime = 2
    contexts[0].getOutputTimestamp = () => ({ contextTime: 1.5 })
    assert.deepEqual(player.status(), { mode: 'web_audio', context: 'running', volume: 0.6, currentTime: 2, renderedTime: 1.5 })
    contexts[0].state = 'suspended'
    assert.deepEqual(player.status(), { mode: 'web_audio', context: 'suspended', volume: 0.6, currentTime: 2 })
    assert.equal(contexts.length, 1)
  } finally { player.close(); restore() }
})

test('同じ受信ストリームでWeb Audioとaudio要素を排他的に切り替え、音量を保持する', () => {
  const { contexts, restore } = setup()
  const original = (globalThis as any).document
  const elements: any[] = []
  ;(globalThis as any).document = {
    createElement(tag: string) {
      assert.equal(tag, 'audio')
      const element = { paused: true, removed: false, srcObject: null, volume: 1, async play() { this.paused = false }, pause() { this.paused = true }, remove() { this.removed = true } }
      elements.push(element)
      return element
    },
    body: { appendChild() {} },
  }
  const player = createAudioPlayer(1.5)
  const stream = {} as MediaStream
  try {
    player.attach(stream)
    player.setMode('audio_element')
    assert.equal(contexts[0].closed, true)
    assert.equal(elements[0].srcObject, stream)
    assert.equal(elements[0].volume, 1)
    assert.equal(elements[0].paused, false)
    assert.equal(player.status().mode, 'audio_element')
    assert.equal(player.outputClock(), undefined)
    player.volume(0.3)
    assert.equal(elements[0].volume, 0.3)
    player.setMode('web_audio')
    assert.equal(elements[0].paused, true)
    assert.equal(elements[0].srcObject, null)
    assert.equal(elements[0].removed, true)
    assert.equal(contexts[1].stream, stream)
    assert.equal(contexts[1].gainNode.gain.value, 0.3)
  } finally { player.close(); restore(); (globalThis as any).document = original }
})
