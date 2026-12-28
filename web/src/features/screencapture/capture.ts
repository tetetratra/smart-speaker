import { encodeCaptureJPEG } from './captureImage.ts'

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
function createCapture(source: Source, send: (message: unknown) => void, onStatus: (status: CaptureStatus) => void) {
  let stream: MediaStream | undefined
  let worker: Worker | undefined
  let grabber: FrameGrabber | undefined
  let mainClone: MediaStreamTrack | undefined
  let generation = 0
  let starting = false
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
    async start() {
      if (!supported || starting || stream) return
      const token = ++generation
      starting = true
      onStatus('starting')
      try {
        // 必ずユーザーのクリックから直接呼び、ブラウザの許可を得る。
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

export function createCameraCapture(send: (message: unknown) => void, onStatus: (status: CaptureStatus) => void) {
  return createCapture({
    prefix:'camera_capture',
    createGrabber:track=>new (imageCaptureAPI()!)(track),
    supported:cameraCaptureSupported(navigator.mediaDevices?.getUserMedia),
    acquire:async()=>{
      // 背面がない／向きを判定できない場合には前面カメラへフォールバックしない。
      if (!navigator.mediaDevices.getSupportedConstraints().facingMode) throw new Error('背面カメラを指定できません')
      const stream = await navigator.mediaDevices.getUserMedia({audio:false,video:{
        width:{ideal:1280},height:{ideal:720},facingMode:{exact:'environment'},
      }})
      if (stream.getVideoTracks()[0]?.getSettings().facingMode !== 'environment') {
        stream.getTracks().forEach(track=>track.stop())
        throw new Error('背面カメラを確認できません')
      }
      return stream
    },
  },send,onStatus)
}
