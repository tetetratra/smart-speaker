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
    capture.handle({ type: 'screen_capture_request', request_id: 'old', deadline:Date.now()+8000 })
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
    capture.handle({ type: 'screen_capture_request', request_id: 'one', deadline:Date.now()+8000 })
    assert.equal(worker.sent.at(-1).type,'capture')
    assert.equal(worker.sent.at(-1).request_id,'one')
    assert.ok(worker.sent.at(-1).deadline>Date.now())
    worker.emit({ type: 'result', request_id: 'one', image: 'data:image/jpeg;base64,fixture' })
    assert.equal(messages.at(-1).image, 'data:image/jpeg;base64,fixture')
    capture.handle({ type: 'screen_capture_request', request_id: 'two', deadline:Date.now()+8000 })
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

test('カメラは背面だけ許可し、要求時のImageCaptureから補正済み画像をJPEGにして停止・取消時は送らない', async () => {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'navigator')
  const oldWindow = (globalThis as any).window
  const oldCapture = (globalThis as any).ImageCapture
  const oldCanvas = (globalThis as any).OffscreenCanvas
  const messages:any[]=[]
  const statuses:string[]=[]
  let acquired:any, stopped=0, closed=0, constructed=0
  let canvasSize:number[]=[]
  const grabs:Array<(bitmap:any)=>void>=[]
  const track={readyState:'live',muted:false,enabled:true,addEventListener(){},getSettings:()=>({facingMode:'environment'}),stop(){stopped++}}
  class CaptureFixture {
    constructor(given:any){assert.equal(given,track);constructed++}
    grabFrame(){return new Promise(resolve=>grabs.push(resolve))}
  }
  class CanvasFixture {
    width:number
    height:number
    constructor(width:number,height:number){this.width=width;this.height=height;canvasSize=[width,height]}
    getContext(){return {drawImage(){}}}
    async convertToBlob(){return new Blob(['jpeg'],{type:'image/jpeg'})}
  }
  const bitmap=()=>({width:720,height:1280,close(){closed++}})
  // 非同期の画像変換・送信処理を完了させる。
  const flush=()=>new Promise(resolve=>setImmediate(resolve))
  try{
    Object.defineProperty(globalThis,'navigator',{configurable:true,value:{mediaDevices:{getSupportedConstraints:()=>({facingMode:true}),getUserMedia:async(constraints:any)=>{acquired=constraints;return {getVideoTracks:()=>[track],getTracks:()=>[track]}}}}})
    ;(globalThis as any).window={setTimeout,clearTimeout}
    ;(globalThis as any).ImageCapture=CaptureFixture
    ;(globalThis as any).OffscreenCanvas=CanvasFixture
    const {createCameraCapture}=await import('./capture.ts')
    const camera=createCameraCapture(m=>messages.push(m),status=>statuses.push(status))
    assert.equal(acquired,undefined)
    await camera.start()
    assert.equal(constructed,1)
    assert.deepEqual(acquired,{audio:false,video:{width:{ideal:1280},height:{ideal:720},facingMode:{exact:'environment'}}})
    assert.equal(grabs.length,0,'許可だけでは撮影しない')
    const permission=messages.at(-1)
    assert.equal(permission.type,'camera_capture_permission')
    camera.handle({type:'camera_capture_status',enabled:true,permission_id:permission.permission_id})
    assert.equal(statuses.at(-1),'on')
    camera.handle({type:'screen_capture_request',request_id:'not-camera', deadline:Date.now()+8000})
    assert.equal(grabs.length,0)
    camera.handle({type:'camera_capture_request',request_id:'camera', deadline:Date.now()+8000})
    grabs.shift()!(bitmap())
    await flush()
    assert.deepEqual(canvasSize,[720,1280],'ブラウザが補正した画像の寸法を維持')
    assert.equal(messages.at(-1).type,'camera_capture_result')
    assert.equal(messages.at(-1).image,'data:image/jpeg;base64,anBlZw==')
    assert.equal(closed,1)
    camera.handle({type:'camera_capture_request',request_id:'expired',deadline:Date.now()-100})
    assert.equal(messages.at(-1).error,'frame_timeout')
    camera.handle({type:'camera_capture_request',request_id:'cancelled',deadline:Date.now()+8000})
    camera.handle({type:'camera_capture_cancel',request_id:'cancelled'})
    grabs.shift()!(bitmap())
    await flush()
    assert.equal(closed,2)
    assert.equal(messages.some(m=>m.request_id==='cancelled'),false)
    camera.handle({type:'camera_capture_request',request_id:'stopped',deadline:Date.now()+8000})
    camera.stop()
    assert.equal(messages.at(-1).enabled,false)
    assert.equal(stopped,1)
    grabs.shift()!(bitmap())
    await flush()
    assert.equal(closed,3)
    assert.equal(messages.some(m=>m.request_id==='stopped'),false)
  }finally{
    if(original)Object.defineProperty(globalThis,'navigator',original)
    ;(globalThis as any).window=oldWindow
    ;(globalThis as any).ImageCapture=oldCapture
    ;(globalThis as any).OffscreenCanvas=oldCanvas
  }
})

test('既知の背面以外のトラックはサーバーに許可しない', async () => {
  const original=Object.getOwnPropertyDescriptor(globalThis,'navigator')
  const oldWindow=(globalThis as any).window
  const oldCapture=(globalThis as any).ImageCapture
  const messages:any[]=[]
  let acquired=0,stopped=0
  const {createCameraCapture}=await import('./capture.ts')
  try{
    ;(globalThis as any).window={setTimeout,clearTimeout}
    ;(globalThis as any).ImageCapture=class {grabFrame(){throw new Error('not called')}}
    for(const facing of ['user','left']){
      const track={getSettings:()=>({facingMode:facing}),stop(){stopped++}}
      Object.defineProperty(globalThis,'navigator',{configurable:true,value:{mediaDevices:{getSupportedConstraints:()=>({facingMode:true}),getUserMedia:async()=>{acquired++;return {getVideoTracks:()=>[track],getTracks:()=>[track]}}}}})
      const statuses:string[]=[]
      await createCameraCapture(m=>messages.push(m),s=>statuses.push(s)).start()
      assert.deepEqual(statuses,['starting','error'])
    }
    assert.equal(acquired,2)
    assert.equal(stopped,2)
    assert.ok(messages.every(m=>m.enabled!==true))
  }finally{
    if(original)Object.defineProperty(globalThis,'navigator',original)
    ;(globalThis as any).window=oldWindow
    ;(globalThis as any).ImageCapture=oldCapture
  }
})

test('ImageCaptureのgrabFrameがない端末は共有不可で、カメラの許可を要求しない', async () => {
  const original=Object.getOwnPropertyDescriptor(globalThis,'navigator')
  const oldCapture=(globalThis as any).ImageCapture
  try{
    Object.defineProperty(globalThis,'navigator',{configurable:true,value:{mediaDevices:{getUserMedia:async()=>{throw new Error('カメラへのアクセスを行ってはいけない')}}}})
    const {createCameraCapture}=await import('./capture.ts')
    for(const api of [undefined,class {}]){
      ;(globalThis as any).ImageCapture=api
      const statuses:string[]=[]
      const camera=createCameraCapture(()=>{assert.fail('許可を送ってはいけない')},s=>statuses.push(s))
      assert.equal(camera.supported,false)
      await camera.start()
      assert.deepEqual(statuses,[])
    }
  }finally{
    if(original)Object.defineProperty(globalThis,'navigator',original)
    ;(globalThis as any).ImageCapture=oldCapture
  }
})

test('カメラ引継ぎの解放状態は取得待ちのトラックを停止するまでbusyを維持する', async () => {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'navigator')
  const oldWindow = (globalThis as any).window
  const oldCapture = (globalThis as any).ImageCapture
  const busy: boolean[] = []
  let allow!: (stream: any) => void
  let stopped = 0
  try {
    Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { mediaDevices: {
      getSupportedConstraints: () => ({ facingMode: true }),
      getUserMedia: () => new Promise(resolve => { allow = resolve }),
    } } })
    ;(globalThis as any).window = { setTimeout, clearTimeout }
    ;(globalThis as any).ImageCapture = class { grabFrame() { throw new Error('not called') } }
    const { createCameraCapture } = await import('./capture.ts')
    const camera = createCameraCapture(() => {}, () => {}, false, state => busy.push(state))
    const acquiring = camera.start()
    assert.equal(busy.at(-1), true)
    camera.stop()
    assert.equal(busy.at(-1), true, '遅れて取得されるカメラも解放するまで待つ')
    const track = { getSettings: () => ({ facingMode: 'environment' }), stop() { stopped++ } }
    allow({ getVideoTracks: () => [track], getTracks: () => [track] })
    await acquiring
    assert.equal(stopped, 1)
    assert.equal(busy.at(-1), false)
  } finally {
    if (original) Object.defineProperty(globalThis, 'navigator', original)
    ;(globalThis as any).window = oldWindow
    ;(globalThis as any).ImageCapture = oldCapture
  }
})
