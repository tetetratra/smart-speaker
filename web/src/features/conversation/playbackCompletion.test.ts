import assert from 'node:assert/strict'
import test from 'node:test'
import { observePlaybackEnd } from './playbackCompletion.ts'

test('最後のフレームが受信され、出力位置が追いついたときだけ確認を送る', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  let received = false
  let rendered = 1
  let acknowledgements = 0
  observePlaybackEnd({
    trackReceived: () => received,
    clock: () => ({ current: 2, rendered }),
    acknowledge: () => { acknowledgements++ },
  })
  t.mock.timers.tick(250)
  assert.equal(acknowledgements, 0)
  received = true
  t.mock.timers.tick(25)
  rendered = 2.01
  t.mock.timers.tick(25)
  assert.equal(acknowledgements, 0)
  rendered = 2.03
  t.mock.timers.tick(25)
  t.mock.timers.tick(100)
  assert.equal(acknowledgements, 1)
})

test('音声の出力を確認できないか切断された端末は確認を送らない', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  let acknowledgements = 0
  let outputAvailable = false
  const stop = observePlaybackEnd({
    trackReceived: () => true,
    clock: () => outputAvailable ? { current: 1, rendered: 3 } : undefined,
    acknowledge: () => { acknowledgements++ },
  })
  t.mock.timers.tick(250)
  assert.equal(acknowledgements, 0)
  stop()
  outputAvailable = true
  t.mock.timers.tick(250)
  assert.equal(acknowledgements, 0)
})
