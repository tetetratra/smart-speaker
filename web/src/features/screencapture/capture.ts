import { acquireCameraStream } from './cameraStream.ts'
import { encodeCaptureJPEG } from './captureImage.ts'
import { cameraPermission, readCameraReloadIntent, saveCameraIntent } from './cameraIntent.ts'

export type CaptureStatus = 'unsupported' | 'off' | 'starting' | 'on' | 'error'

export function safariCaptureSupported(userAgent: string, getDisplayMedia: unknown) {
  return typeof getDisplayMedia === 'function'
    && /AppleWebKit\//.test(userAgent) && /Safari\//.test(userAgent) && /Version\//.test(userAgent)
    && !/(Chrome\/|Chromium\/|CriOS\/|FxiOS\/|EdgiOS\/|Edg\/|OPiOS\/|OPR\/|Android)/.test(userAgent)
}

type FrameGrabber = { grabFrame: () => Promise<ImageBitmap> }
type FrameGrabberConstructor = new (track: MediaStreamTrack) => FrameGrabber
function imageCaptureAPI() {
  return (globalThis as unknown as { ImageCapture?: FrameGrabberConstructor }).ImageCapture
}
export function cameraCaptureSupported(getUserMedia: unknown) {
  const Capture = imageCaptureAPI()
  return typeof getUserMedia === 'function' && typeof Capture?.prototype.grabFrame === 'function'
}

type Processor = new (options: {track:MediaStreamTrack; maxBufferSize:number}) => { readable:ReadableStream<VideoFrame> }
type Source = {
  prefix: 'screen_capture' | 'camera_capture'
  supported: boolean
  acquire: () => Promise<MediaStream>
  createGrabber?: (track: MediaStreamTrack) => FrameGrabber
}

// ブラウザの許可は接続中のタブのみ。画面共有とカメラで同じ要求・応答・停止処理を使う。
function createCapture(source: Source, send: (message: unknown) => void, onStatus: (status: CaptureStatus) => void, onBusyChange: (busy: boolean) => void = () => {}) {
  let stream: MediaStream | undefined
  let worker: Worker | undefined
  let grabber: FrameGrabber | undefined
  let mainClone: MediaStreamTrack | undefined
  let generation = 0
  let starting = false
  let acquiring = 0
  const publishBusy = () => onBusyChange(acquiring > 0 || !!stream)
  let permissionTimer: number | undefined
  const pending = new Map<string, {timer:number; deadline:number}>()
  const {supported,prefix} = source
  const messageType = (type:string) => prefix+"_"+type

  const stop = (status: CaptureStatus = 'off') => {
    const active = starting || !!stream
    generation++
    starting = false
    window.clearTimeout(permissionTimer)
    for (const {timer} of pending.values()) window.clearTimeout(timer)
    pending.clear()
    // 先にサーバーの許可を取り消し、遅れて届くフレームも無効にする。
    if (supported && active) send({ type: messageType('permission'), enabled: false, permission_id: generation })
    stream?.getTracks().forEach(track => track.stop())
    stream = undefined
    grabber = undefined
    mainClone?.stop()
    mainClone = undefined
    const old = worker
    worker = undefined
    if (old) {
      // Worker側のクローントラックも停止してから終了する。応答しなければ強制終了する。
      const timer = window.setTimeout(() => old.terminate(), 1000)
      old.onmessage = ({ data }) => {
        if (data?.type === 'stopped') { window.clearTimeout(timer); old.terminate() }
      }
      old.postMessage({ type: 'stop' })
    }
    publishBusy()
    onStatus(supported ? status : 'unsupported')
  }

  function trackAvailable(track: MediaStreamTrack) {
    return track.readyState === 'live' && !track.muted && track.enabled !== false
  }

  function ready(token: number, track: MediaStreamTrack) {
    if (generation !== token || !starting) return
    window.clearTimeout(permissionTimer)
    if (!trackAvailable(track)) { stop('error'); return }
    permissionTimer = window.setTimeout(() => { if (generation === token && starting) stop('error') }, 3000)
    send({ type: messageType('permission'), enabled: true, permission_id: token })
  }

  // WorkerとImageCaptureは同じ期限・権限・結果検証を通してから画像を送る。
  function finish(id: string, request: {timer:number; deadline:number}, track: MediaStreamTrack, image: unknown) {
    if (pending.get(id) !== request) return
    window.clearTimeout(request.timer)
    pending.delete(id)
    if (Date.now() >= request.deadline) return
    if (!trackAvailable(track)) {
      send({ type: messageType('result'), request_id: id, error: 'track_unavailable' })
      return
    }
    if (typeof image === 'string' && image.startsWith('data:image/jpeg;base64,') && image.length <= 4 * 1024 * 1024) {
      send({ type: messageType('result'), request_id: id, image })
    } else send({ type: messageType('result'), request_id: id, error: 'encode_failed' })
  }

  async function grab(current: FrameGrabber, id: string, request: {timer:number; deadline:number}, track: MediaStreamTrack) {
    let bitmap: ImageBitmap | undefined
    let image: string | undefined
    try {
      bitmap = await current.grabFrame()
      if (pending.get(id) !== request || Date.now() >= request.deadline) return
      if (trackAvailable(track)) image = await encodeCaptureJPEG(bitmap)
    } catch { /* 取得エラーは共通の結果処理で返す。 */ }
    finally { bitmap?.close() }
    finish(id, request, track, image)
  }

  return {
    supported,
    stop,
    async start(checkPermission?: () => Promise<boolean>) {
      if (!supported || starting || stream) return
      const token = ++generation
      starting = true
      acquiring++
      publishBusy()
      onStatus('starting')
      try {
        // 通常はユーザーのクリックから直接許可を得る。自動復帰の場合だけ、取得の直前に既存権限を確認する。
        if (checkPermission) {
          const allowed = await checkPermission()
          if (generation !== token) return
          if (!allowed) { stop(); return }
        }
        const captured = await source.acquire()
        if (generation !== token) {
          captured.getTracks().forEach(track => track.stop())
          return
        }
        stream = captured
        const track = captured.getVideoTracks()[0]
        if (!track || track.readyState !== 'live') throw new Error('共有の映像がありません')
        track.addEventListener('ended', () => { if (generation === token) stop() }, { once: true })
        if (source.createGrabber) {
          // カメラは標準APIが映像の向きを補正したImageBitmapを要求時に受け取る。
          // 画面共有のバックグラウンド用Workerはそのまま使う。
          grabber = source.createGrabber(track)
          if (track.muted) {
            permissionTimer = window.setTimeout(() => { if (generation === token && starting) stop('error') }, 5000)
            track.addEventListener('unmute', () => ready(token, track), { once: true })
          } else ready(token, track)
          return
        }
        const current = new Worker(new URL('./captureWorker.ts', import.meta.url), { type: 'module' })
        worker = current
        current.onerror = () => { if (generation === token) stop('error') }
        current.onmessage = ({ data }) => {
          if (generation !== token || current !== worker) return
          if (data?.type === 'failed') { stop('error'); return }
          if (data?.type === 'ready') ready(token, track)
          if (data?.type !== 'result' || typeof data.request_id !== 'string') return
          const request = pending.get(data.request_id)
          if (request) finish(data.request_id, request, track, data.image)
        }
        // 元のトラックはブラウザの終了通知を受けるために保持する。
        const clone = track.clone()
        try {
          // ChromiumではProcessorをメインスレッドに持つので、フレームのReadableStreamをWorkerへ転送する。
          // Safariでは従来通りWorker側でProcessorを作る。JPEG化・要求時だけ取得する処理は共通。
          const MainProcessor = (globalThis as unknown as { MediaStreamTrackProcessor?: Processor }).MediaStreamTrackProcessor
          if (MainProcessor) {
            mainClone = clone
            const readable = new MainProcessor({track:clone,maxBufferSize:1}).readable
            current.postMessage({type:'start',readable},[readable as unknown as Transferable])
          } else current.postMessage({ type: 'start', track: clone }, [clone as unknown as Transferable])
        } catch (err) { clone.stop(); throw err }
        permissionTimer = window.setTimeout(() => { if (generation === token && starting) stop('error') }, 5000)
      } catch {
        if (generation === token) stop('error')
      } finally {
        acquiring--
        publishBusy()
      }
    },
    handle(message: unknown) {
      if (!message || typeof message !== 'object') return
      const { type, request_id: id, enabled, permission_id: permissionID, deadline } = message as Record<string, unknown>
      if (type === messageType('status')) {
        if (enabled === true && permissionID === generation && starting && stream) {
          window.clearTimeout(permissionTimer)
          starting = false
          onStatus('on')
        }
        return
      }
      if (typeof id !== 'string') return
      if(type===messageType('cancel')){
        const request=pending.get(id)
        if(request){window.clearTimeout(request.timer);pending.delete(id);worker?.postMessage({type:'cancel',request_id:id})}
        return
      }
      if (type !== messageType('request')) return
      if(typeof deadline!=='number' || !Number.isFinite(deadline) || Date.now()>=deadline){
        send({type:messageType('result'),request_id:id,error:'frame_timeout'})
        return
      }
      const current = worker
      const track = stream?.getVideoTracks()[0]
      if ((!current && !grabber) || starting || !track || !trackAvailable(track)) {
        send({ type: messageType('result'), request_id: id, error: 'track_unavailable' })
        return
      }
      if (pending.has(id)) return
      const timer = window.setTimeout(() => {
        pending.delete(id)
        current?.postMessage({ type: 'cancel', request_id: id })
        send({ type: messageType('result'), request_id: id, error: 'frame_timeout' })
      }, Math.min(5000, Math.max(0,deadline-Date.now())))
      const request = {timer,deadline}
      pending.set(id, request)
      if (grabber) void grab(grabber, id, request, track)
      else current?.postMessage({ type: 'capture', request_id: id, deadline })
    },
  }
}

export function createScreenCapture(send: (message: unknown) => void, onStatus: (status: CaptureStatus) => void) {
  return createCapture({
    prefix:'screen_capture',
    supported:safariCaptureSupported(navigator.userAgent,navigator.mediaDevices?.getDisplayMedia),
    acquire:()=>navigator.mediaDevices.getDisplayMedia({video:true,audio:false}),
  },send,onStatus)
}

// 拡張機能は自身の明示設定を保持するため、タブ内の再読み込み用の意思は使わない。
export function createCameraCapture(send: (message: unknown) => void, onStatus: (status: CaptureStatus) => void, persistTabIntent = true, onBusyChange?: (busy: boolean) => void) {
  let shouldRestore = persistTabIntent && readCameraReloadIntent()
  let preserveIntent = false
  let restorePermission: AbortController | undefined
  const cancelPermissionCheck = () => {
    restorePermission?.abort()
    restorePermission = undefined
  }
  const capture = createCapture({
    prefix:'camera_capture',
    createGrabber:track=>new (imageCaptureAPI()!)(track),
    supported:cameraCaptureSupported(navigator.mediaDevices?.getUserMedia),
    acquire:()=>acquireCameraStream(),
  }, send, status => {
    if (status === 'on') {
      if (persistTabIntent) saveCameraIntent(true)
      // 手動ONの成立後も、ブラウザが権限の状態を提供する場合は失効を監視する。
      if (!restorePermission) {
        const controller = new AbortController()
        restorePermission = controller
        void cameraPermission().then(permission => {
          if (controller.signal.aborted || !permission) return
          if (permission.state === 'denied') { capture.stop(); return }
          watchPermission(permission, controller)
        })
      }
    }
    else if (status !== 'starting') {
      cancelPermissionCheck()
      if (persistTabIntent && !preserveIntent) saveCameraIntent(false)
    }
    onStatus(status)
  }, onBusyChange)
  if (persistTabIntent && !capture.supported) saveCameraIntent(false)

  function watchPermission(permission: PermissionStatus, controller: AbortController) {
    // 取得待ちや共有中に権限が失効したら、遅れて届くトラックも共通の停止処理で破棄する。
    permission.addEventListener('change', () => {
      if (permission.state !== 'granted' && !controller.signal.aborted) capture.stop()
    }, { signal: controller.signal })
  }

  // 画面・音声の共通接続が確立してから、一回だけ再読み込みの意思を消費する。
  const startAuthorized = async () => {
    if (!capture.supported) { onStatus('unsupported'); return }
    const controller = new AbortController()
    restorePermission = controller
    await capture.start(async () => {
      const permission = await cameraPermission()
      if (controller.signal.aborted || !permission || permission.state !== 'granted') return false
      watchPermission(permission, controller)
      return permission.state === 'granted'
    })
  }
  return {
    supported: capture.supported,
    handle: capture.handle,
    async restore() {
      if (!shouldRestore) return
      shouldRestore = false
      await startAuthorized()
    },
    startAuthorized,
    start() {
      shouldRestore = false
      return capture.start()
    },
    stop() {
      shouldRestore = false
      capture.stop()
    },
    // 再接続・再読み込みに伴う停止は本人の明示OFFではない。現在の映像と進行中の取得は必ず止める。
    suspend(pageLeaving = false) {
      if (pageLeaving) shouldRestore = false
      preserveIntent = true
      try { capture.stop() } finally { preserveIntent = false }
    },
  }
}
