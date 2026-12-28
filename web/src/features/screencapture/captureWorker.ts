// Safariのトラック、またはChromiumのProcessorから転送されたReadableStreamを読む。
// 描画通知に依存せず、共有トラックから届くフレームだけを読む。
type Processor = new (options: { track: MediaStreamTrack; maxBufferSize: number }) => { readable: ReadableStream<VideoFrame> }
const scope = globalThis as unknown as {
  MediaStreamTrackProcessor?: Processor
  postMessage: (message: unknown) => void
  onmessage: ((event: MessageEvent) => void) | null
}
let track: MediaStreamTrack | undefined
let reader: ReadableStreamDefaultReader<VideoFrame> | undefined
let stopped = false
const requests = new Map<string,number>()

function stop() {
  stopped = true
  requests.clear()
  track?.stop()
  void reader?.cancel().catch(() => {})
  scope.postMessage({ type: 'stopped' })
}

async function jpeg(frame: VideoFrame): Promise<string> {
  const scale = Math.min(1, 1920 / Math.max(frame.displayWidth, frame.displayHeight))
  const canvas = new OffscreenCanvas(Math.round(frame.displayWidth * scale), Math.round(frame.displayHeight * scale))
  const context = canvas.getContext('2d')
  if (!context || !canvas.width || !canvas.height) throw new Error('invalid frame')
  context.drawImage(frame, 0, 0, canvas.width, canvas.height)
  const blob = await canvas.convertToBlob({ type: 'image/jpeg', quality: 0.85 })
  canvas.width = canvas.height = 0
  if (blob.type !== 'image/jpeg' || !blob.size || blob.size > 3 * 1024 * 1024) throw new Error('invalid jpeg')
  const bytes = new Uint8Array(await blob.arrayBuffer())
  let binary = ''
  for (let i = 0; i < bytes.length; i += 16384) binary += String.fromCharCode(...bytes.subarray(i, i + 16384))
  const image = `data:image/jpeg;base64,${btoa(binary)}`
  if (image.length > 4 * 1024 * 1024) throw new Error('image too large')
  return image
}

async function start(source?: MediaStreamTrack, readable?: ReadableStream<VideoFrame>) {
  track = source
  try {
    if (readable) reader=readable.getReader()
    else {
      if (!scope.MediaStreamTrackProcessor || !source) throw new Error('unsupported track processor')
      reader = new scope.MediaStreamTrackProcessor({ track: source, maxBufferSize: 1 }).readable.getReader()
    }
    let ready = false
    while (!stopped) {
      const { value: frame, done } = await reader.read()
      if (done) break
      if (!frame) continue
      try {
        if (stopped) break
        if (!ready) {
          ready = true
          scope.postMessage({ type: 'ready' })
        }
        // フレームを溜めず、要求後に到着した1枚だけをJPEG化する。
        const ids = [...requests.keys()].filter(id=>{const deadline=requests.get(id)!;if(Date.now()>=deadline){requests.delete(id);return false};return true})
        if (!ids.length) continue
        let image: string | undefined
        try { image = await jpeg(frame) } catch { /* エラーは定型コードで返す */ }
        for (const id of ids) {
          const deadline=requests.get(id)
          if (!requests.delete(id) || stopped || deadline===undefined || Date.now()>=deadline) continue
          scope.postMessage(image === undefined
            ? { type: 'result', request_id: id, error: 'encode_failed' }
            : { type: 'result', request_id: id, image })
        }
      } finally {
        frame.close()
      }
    }
    if (!stopped) scope.postMessage({ type: 'failed' })
  } catch {
    if (!stopped) scope.postMessage({ type: 'failed' })
  } finally {
    track?.stop()
    requests.clear()
    reader?.releaseLock()
  }
}

scope.onmessage = ({ data }) => {
  if (data?.type === 'start' && !reader && !track && !stopped) void start(data.track,data.readable)
  else if (data?.type === 'stop') stop()
  else if (data?.type === 'capture' && !stopped && typeof data.request_id === 'string' && typeof data.deadline==='number' && Date.now()<data.deadline) requests.set(data.request_id,data.deadline)
  else if (data?.type === 'cancel') requests.delete(data.request_id)
}
