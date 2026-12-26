import test from 'node:test'
import assert from 'node:assert/strict'
import { createScreenCapture, safariCaptureSupported } from './capture.ts'

const safari = 'Mozilla/5.0 (iPhone; CPU iPhone OS 27_0 like Mac OS X) AppleWebKit/605.1.15 Version/27.0 Mobile/15E148 Safari/604.1'

test('画面共有のAPIがあるSafariのみ設定を使える', () => {
  assert.equal(safariCaptureSupported(safari, () => {}), true)
  assert.equal(safariCaptureSupported(safari, undefined), false)
  assert.equal(safariCaptureSupported(safari + ' CriOS/100', () => {}), false)
  assert.equal(safariCaptureSupported(safari + ' FxiOS/100', () => {}), false)
  assert.equal(safariCaptureSupported(safari + ' EdgiOS/100', () => {}), false)
})

test('許可待ち中に停止してから許可された映像も停止し、サーバーに許可を送らない', async () => {
  const navigatorDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'navigator')
  const oldWindow = (globalThis as any).window
  let allow!: (value: any) => void
  let stopped = false
  const messages: any[] = []
  const statuses: string[] = []
  try {
    Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { userAgent: safari, mediaDevices: { getDisplayMedia: () => new Promise(resolve => { allow = resolve }) } } })
    ;(globalThis as any).window = { clearTimeout() {} }
    const capture = createScreenCapture(message => messages.push(message), status => statuses.push(status))
    const starting = capture.start()
    capture.stop()
    allow({ getTracks: () => [{ stop: () => { stopped = true } }] })
    await starting
    assert.equal(stopped, true)
    assert.deepEqual(statuses, ['starting', 'off'])
    assert.equal(messages.some(msg => msg.enabled), false)
    capture.handle({ type: 'screen_capture_request', request_id: 'old' })
    assert.equal(messages.at(-1).error, 'track_unavailable')
  } finally {
    if (navigatorDescriptor) Object.defineProperty(globalThis, 'navigator', navigatorDescriptor)
    ;(globalThis as any).window = oldWindow
  }
})

test('トラックからの初回フレームを待って許可・停止し、過去のWorker応答を破棄する', async () => {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'navigator')
  const oldWindow = (globalThis as any).window
  const oldWorker = (globalThis as any).Worker
  const messages: any[] = []
  const statuses: string[] = []
  let trackStopped = false
  let worker: any
  const clone = { stop() {} }
  const track = { readyState: 'live', muted: false, addEventListener() {}, clone: () => clone, stop: () => { trackStopped = true } }
  class WorkerFixture {
    onmessage: ((event: any) => void) | null = null
    onerror: (() => void) | null = null
    sent: any[] = []
    terminated = false
    constructor() { worker = this }
    postMessage(message: any) { this.sent.push(message) }
    terminate() { this.terminated = true }
    emit(data: any) { this.onmessage?.({ data }) }
  }
  try {
    Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { userAgent: safari, mediaDevices: { getDisplayMedia: async () => ({ getVideoTracks: () => [track], getTracks: () => [track] }) } } })
    ;(globalThis as any).window = { setTimeout, clearTimeout }
    ;(globalThis as any).Worker = WorkerFixture
    const capture = createScreenCapture(message => messages.push(message), status => statuses.push(status))
    await capture.start()
    assert.equal(worker.sent[0].type, 'start')
    assert.equal(messages.some(msg => msg.enabled), false)
    worker.emit({ type: 'ready' })
    const permit = messages.at(-1)
    capture.handle({ type: 'screen_capture_status', enabled: true, permission_id: permit.permission_id })
    assert.equal(statuses.at(-1), 'on')
    capture.handle({ type: 'screen_capture_request', request_id: 'one' })
    assert.deepEqual(worker.sent.at(-1), { type: 'capture', request_id: 'one' })
    worker.emit({ type: 'result', request_id: 'one', image: 'data:image/jpeg;base64,fixture' })
    assert.equal(messages.at(-1).image, 'data:image/jpeg;base64,fixture')
    capture.handle({ type: 'screen_capture_request', request_id: 'two' })
    const oldHandler = worker.onmessage
    capture.stop()
    assert.equal(trackStopped, true)
    assert.equal(messages.at(-1).enabled, false)
    assert.equal(worker.sent.at(-1).type, 'stop')
    oldHandler({ data: { type: 'result', request_id: 'two', image: 'data:image/jpeg;base64,stale' } })
    worker.emit({ type: 'stopped' })
    assert.equal(worker.terminated, true)
    assert.equal(messages.some(msg => msg.request_id === 'two'), false)
  } finally {
    if (original) Object.defineProperty(globalThis, 'navigator', original)
    ;(globalThis as any).window = oldWindow
    ;(globalThis as any).Worker = oldWorker
  }
})
