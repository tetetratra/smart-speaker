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
    assert.equal(messages.at(-1).error, '画面キャプチャを取得できませんでした')
  } finally {
    if (navigatorDescriptor) Object.defineProperty(globalThis, 'navigator', navigatorDescriptor)
    ;(globalThis as any).window = oldWindow
  }
})
