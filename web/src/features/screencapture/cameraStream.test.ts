import test from 'node:test'
import assert from 'node:assert/strict'
import { acquireCameraStream } from './cameraStream.ts'

function fixture(facing: Array<string | undefined>, supported = true, fail?: Error) {
  const calls: MediaStreamConstraints[] = []
  let stopped = 0
  const streams = facing.map(mode => {
    const track = { getSettings: () => ({ facingMode: mode }), stop: () => stopped++ }
    return { getVideoTracks: () => [track], getTracks: () => [track] }
  })
  const media = {
    getSupportedConstraints: () => ({ facingMode: supported }),
    async getUserMedia(constraints: MediaStreamConstraints) {
      calls.push(constraints)
      if (calls.length === 1 && fail) throw fail
      return streams.shift()
    },
  } as unknown as MediaDevices
  return { media, calls, stopped: () => stopped }
}
const facingError = Object.assign(new Error('constraint'), { name: 'OverconstrainedError', constraint: 'facingMode' })

test('背面カメラを指定できる場合は既定カメラへ切り替えない', async () => {
  const f = fixture(['environment'])
  await acquireCameraStream(f.media)
  assert.deepEqual((f.calls[0].video as MediaTrackConstraints).facingMode, { exact: 'environment' })
  assert.equal(f.calls.length, 1)
  assert.equal(f.stopped(), 0)
})
test('方向の指定ができない場合は既定のカメラを使う', async () => {
  for (const f of [fixture([undefined], false), fixture([undefined], true, facingError), fixture([undefined])]) {
    await acquireCameraStream(f.media)
    assert.equal(f.stopped(), 0)
  }
  const f = fixture([undefined], true, facingError)
  await acquireCameraStream(f.media)
  assert.equal(f.calls.length, 2)
  assert.equal((f.calls[1].video as MediaTrackConstraints).facingMode, undefined)
  assert.equal(f.calls.every(call => call.audio === false), true)
})
test('既知の前面・左右のカメラは使わず、取得した映像も停止する', async () => {
  for (const direction of ['user', 'left', 'right']) {
    for (const f of [fixture([direction]), fixture([direction], false), fixture([direction], true, facingError)]) {
      await assert.rejects(acquireCameraStream(f.media), /背面/)
      assert.equal(f.stopped(), 1)
    }
  }
})
test('許可拒否・デバイス利用中・別の制約エラーでは再取得しない', async () => {
  for (const failure of [
    Object.assign(new Error('denied'), { name: 'NotAllowedError' }),
    Object.assign(new Error('busy'), { name: 'NotReadableError' }),
    Object.assign(new Error('constraint'), { name: 'OverconstrainedError', constraint: 'width' }),
  ]) {
    const f = fixture([undefined], true, failure)
    await assert.rejects(acquireCameraStream(f.media), failure)
    assert.equal(f.calls.length, 1)
  }
})
