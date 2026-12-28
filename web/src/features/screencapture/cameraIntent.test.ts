import test from 'node:test'
import assert from 'node:assert/strict'
import { createCameraCapture } from './capture.ts'
import { readCameraReloadIntent, saveCameraIntent } from './cameraIntent.ts'

class CameraPermission extends EventTarget {
  state: PermissionState
  constructor(state: PermissionState) { super(); this.state = state }
  change(state: PermissionState) { this.state = state; this.dispatchEvent(new Event('change')) }
}

function fixture(type: NavigationTimingType, query: (() => Promise<CameraPermission>) | undefined, pendingAcquire = false) {
  const descriptors = new Map(['window', 'performance', 'navigator', 'ImageCapture'].map(name => [name, Object.getOwnPropertyDescriptor(globalThis, name)]))
  let asks = 0, acquires = 0, stops = 0
  let allow!: () => void
  const stored = new Map<string, string>()
  const messages: any[] = [], statuses: string[] = []
  const track = {
    readyState: 'live', muted: false, enabled: true,
    getSettings: () => ({ facingMode: 'environment' }),
    addEventListener() {}, stop() { stops++ },
  }
  const stream = { getTracks: () => [track], getVideoTracks: () => [track] }
  Object.defineProperties(globalThis, {
    window: { configurable: true, value: {
      setTimeout, clearTimeout, name: '',
      sessionStorage: { getItem: (key: string) => stored.get(key) ?? null, setItem: (key: string, value: string) => stored.set(key, value), removeItem: (key: string) => stored.delete(key) },
    } },
    performance: { configurable: true, value: { getEntriesByType: () => [{ type }] } },
    navigator: { configurable: true, value: {
      permissions: query && { query: async (descriptor: { name: string }) => { asks++; assert.equal(descriptor.name, 'camera'); return query() } },
      mediaDevices: {
        getSupportedConstraints: () => ({ facingMode: true }),
        getUserMedia: async (constraints: any) => {
          acquires++
          assert.deepEqual(constraints.video.facingMode, { exact: 'environment' })
          assert.equal(constraints.audio, false)
          if (pendingAcquire) await new Promise<void>(resolve => { allow = resolve })
          return stream
        },
      },
    } },
    ImageCapture: { configurable: true, value: class { grabFrame() { throw new Error('撮影要求なしでは使わない') } } },
  })
  const create = () => createCameraCapture(message => messages.push(message), status => statuses.push(status))
  const ack = (camera: ReturnType<typeof createCameraCapture>) => {
    const permission = messages.at(-1)
    assert.equal(permission.type, 'camera_capture_permission')
    assert.equal(permission.enabled, true)
    camera.handle({ type: 'camera_capture_status', enabled: true, permission_id: permission.permission_id })
  }
  return {
    create, ack, messages, statuses, stored,
    counts: () => ({ asks, acquires, stops }),
    allow: () => allow(),
    cleanup() {
      for (const [name, descriptor] of descriptors) {
        if (descriptor) Object.defineProperty(globalThis, name, descriptor)
        else delete (globalThis as any)[name]
      }
    },
  }
}
const flush = () => new Promise<void>(resolve => setImmediate(resolve))

test('最初の表示や新規タブに複製された共有意思では復帰しない。本人のONが成立したときだけ保存する', async () => {
  const f = fixture('navigate', async () => new CameraPermission('granted'))
  try {
    saveCameraIntent(true) // openerからの複製を想定
    const camera = f.create()
    await camera.restore()
    assert.deepEqual(f.counts(), { asks: 0, acquires: 0, stops: 0 })
    assert.equal(f.stored.size, 0)
    await camera.start()
    assert.equal(f.stored.size, 0, '成立する前は共有意思を保存しない')
    assert.equal(f.counts().asks, 0, '手動操作には権限の事前確認を強制しない')
    f.ack(camera)
    assert.equal(f.stored.size, 1)
    assert.equal(f.counts().asks, 1, '手動操作の成立後に権限を監視する')
    camera.stop()
    assert.equal(f.stored.size, 0)
  } finally { f.cleanup() }
})

test('再読み込み後の初回接続で、保存済みかつ既存権限ありの場合だけ一度復帰する', async () => {
  const f = fixture('reload', async () => new CameraPermission('granted'))
  try {
    saveCameraIntent(true)
    const camera = f.create()
    camera.suspend() // connect直前の既存停止経路
    assert.equal(readCameraReloadIntent(), true)
    await camera.restore()
    f.ack(camera)
    assert.equal(f.counts().acquires, 1)
    camera.suspend()
    assert.equal(readCameraReloadIntent(), true)
    await camera.restore() // 同じページでの再接続
    assert.deepEqual(f.counts(), { asks: 1, acquires: 1, stops: 1 })
    camera.stop() // 明示OFF
    assert.equal(readCameraReloadIntent(), false)
    await f.create().restore()
    assert.equal(f.counts().acquires, 1)
  } finally { f.cleanup() }
})

test('権限がprompt・denied・不明・非対応なら自動要求を行わず、本人の手動操作に任せる', async () => {
  for (const query of [
    async () => new CameraPermission('prompt'),
    async () => new CameraPermission('denied'),
    async () => { throw new Error('unknown permission') },
    undefined,
  ]) {
    const f = fixture('reload', query)
    try {
      saveCameraIntent(true)
      const camera = f.create()
      await camera.restore()
      assert.equal(f.counts().acquires, 0)
      assert.equal(f.messages.some(message => message.enabled === true), false)
      assert.equal(f.statuses.at(-1), 'off')
      assert.equal(readCameraReloadIntent(), false)
      await camera.restore()
      assert.equal(f.counts().acquires, 0)
      await camera.start()
      f.ack(camera)
      assert.equal(f.counts().acquires, 1)
      assert.equal(readCameraReloadIntent(), true)
      camera.stop()
    } finally { f.cleanup() }
  }
})

test('復帰の権限確認中に明示OFFやページ離脱しても、遅れて許可済みと判明した結果は使わない', async () => {
  for (const leave of [false, true]) {
    let grant!: (permission: CameraPermission) => void
    const f = fixture('reload', () => new Promise(resolve => { grant = resolve }))
    try {
      saveCameraIntent(true)
      const camera = f.create()
      const restore = camera.restore()
      assert.equal(f.statuses.at(-1), 'starting')
      if (leave) camera.suspend(true)
      else camera.stop()
      grant(new CameraPermission('granted'))
      await restore
      await camera.restore()
      assert.equal(f.counts().acquires, 0)
      assert.equal(f.messages.some(message => message.enabled === true), false)
      assert.equal(readCameraReloadIntent(), leave)
    } finally { f.cleanup() }
  }
})

test('取得待ちの間に接続を失うか権限が失効した場合は遅れて得たカメラを停止し、共有許可を送らない', async () => {
  for (const revoke of [false, true]) {
    const permission = new CameraPermission('granted')
    const f = fixture('reload', async () => permission, true)
    try {
      saveCameraIntent(true)
      const camera = f.create()
      const restore = camera.restore()
      await flush()
      assert.equal(f.counts().acquires, 1)
      if (revoke) permission.change('denied')
      else camera.suspend()
      f.allow()
      await restore
      assert.equal(f.counts().stops, 1)
      assert.equal(f.messages.some(message => message.enabled === true), false)
      assert.equal(readCameraReloadIntent(), !revoke)
      await camera.restore()
      assert.equal(f.counts().acquires, 1)
    } finally { f.cleanup() }
  }
})

test('共有中にブラウザ権限が失効したら共有を止め、次回再読み込み用の意思を消去する', async () => {
  const permission = new CameraPermission('granted')
  const f = fixture('reload', async () => permission)
  try {
    saveCameraIntent(true)
    const camera = f.create()
    await camera.restore()
    f.ack(camera)
    permission.change('prompt')
    assert.equal(f.statuses.at(-1), 'off')
    assert.equal(f.counts().stops, 1)
    assert.equal(f.messages.at(-1).enabled, false)
    assert.equal(readCameraReloadIntent(), false)
  } finally { f.cleanup() }
})

test('初回接続確立前のpagehide・アンマウントは、後から接続通知を受けても復帰しない', async () => {
  const f = fixture('reload', async () => new CameraPermission('granted'))
  try {
    saveCameraIntent(true)
    const camera = f.create()
    camera.suspend(true)
    await camera.restore()
    assert.deepEqual(f.counts(), { asks: 0, acquires: 0, stops: 0 })
    assert.equal(readCameraReloadIntent(), true)
  } finally { f.cleanup() }
})

test('カメラ許可の確認待ちに明示OFFしたら遅れて届く共有状態で保存を復活させない', async () => {
  const f = fixture('reload', async () => new CameraPermission('granted'))
  try {
    saveCameraIntent(true)
    const camera = f.create()
    await camera.restore()
    const permit = f.messages.at(-1)
    assert.equal(permit.enabled, true)
    camera.stop()
    camera.handle({ type: 'camera_capture_status', enabled: true, permission_id: permit.permission_id })
    assert.equal(f.statuses.at(-1), 'off')
    assert.equal(readCameraReloadIntent(), false)
    assert.equal(f.counts().stops, 1)
  } finally { f.cleanup() }
})

test('初期化前にreloadした新規タブでも複製された共有意思は無効', async () => {
  const f = fixture('reload', async () => new CameraPermission('granted'))
  try {
    saveCameraIntent(true)
    window.name = '' // 新しい閲覧コンテキストにはopenerのタブ名がコピーされない。
    const camera = f.create()
    await camera.restore()
    assert.deepEqual(f.counts(), { asks: 0, acquires: 0, stops: 0 })
    assert.equal(f.stored.size, 0)
  } finally { f.cleanup() }
})

test('手動ON後に権限が失効したら明示ONの意思も消去する', async () => {
  const permission = new CameraPermission('granted')
  const f = fixture('navigate', async () => permission)
  try {
    const camera = f.create()
    await camera.start()
    f.ack(camera)
    await flush()
    assert.equal(f.stored.size, 1)
    permission.change('denied')
    assert.equal(f.statuses.at(-1), 'off')
    assert.equal(f.counts().stops, 1)
    assert.equal(f.stored.size, 0)
  } finally { f.cleanup() }
})
