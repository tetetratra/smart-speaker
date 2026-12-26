export type CaptureStatus = 'unsupported' | 'off' | 'starting' | 'on' | 'error'

export function safariCaptureSupported(userAgent: string, getDisplayMedia: unknown) {
  return typeof getDisplayMedia === 'function'
    && /AppleWebKit\//.test(userAgent) && /Safari\//.test(userAgent) && /Version\//.test(userAgent)
    && !/(Chrome\/|Chromium\/|CriOS\/|FxiOS\/|EdgiOS\/|Edg\/|OPiOS\/|OPR\/|Android)/.test(userAgent)
}

// ブラウザの許可と画面共有は接続中のタブにのみ有効。自動的な再許可はしない。
export function createScreenCapture(send: (message: unknown) => void, onStatus: (status: CaptureStatus) => void) {
  let stream: MediaStream | undefined
  let worker: Worker | undefined
  let generation = 0
  let starting = false
  let permissionTimer: number | undefined
  const pending = new Map<string, number>()
  const supported = safariCaptureSupported(navigator.userAgent, navigator.mediaDevices?.getDisplayMedia)

  const stop = (status: CaptureStatus = 'off') => {
    const active = starting || !!stream
    generation++
    starting = false
    window.clearTimeout(permissionTimer)
    for (const timer of pending.values()) window.clearTimeout(timer)
    pending.clear()
    // 先にサーバーの許可を取り消し、遅れて届くフレームも無効にする。
    if (supported && active) send({ type: 'screen_capture_permission', enabled: false, permission_id: generation })
    stream?.getTracks().forEach(track => track.stop())
    stream = undefined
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

  return {
    supported,
    stop,
    async start() {
      if (!supported || starting || stream) return
      const token = ++generation
      starting = true
      onStatus('starting')
      try {
        // 必ずユーザーのクリックから直接呼び、ブラウザの画面共有ダイアログを出す。
        const captured = await navigator.mediaDevices.getDisplayMedia({ video: true, audio: false })
        if (generation !== token) {
          captured.getTracks().forEach(track => track.stop())
          return
        }
        stream = captured
        const track = captured.getVideoTracks()[0]
        if (!track || track.readyState !== 'live') throw new Error('画面共有の映像がありません')
        track.addEventListener('ended', () => { if (generation === token) stop() }, { once: true })
        const current = new Worker(new URL('./captureWorker.ts', import.meta.url), { type: 'module' })
        worker = current
        current.onerror = () => { if (generation === token) stop('error') }
        current.onmessage = ({ data }) => {
          if (generation !== token || current !== worker) return
          if (data?.type === 'failed') { stop('error'); return }
          if (data?.type === 'ready' && starting) {
            window.clearTimeout(permissionTimer)
            if (track.readyState !== 'live' || track.muted) { stop('error'); return }
            send({ type: 'screen_capture_permission', enabled: true, permission_id: token })
            permissionTimer = window.setTimeout(() => { if (generation === token && starting) stop('error') }, 3000)
          }
          if (data?.type !== 'result' || typeof data.request_id !== 'string') return
          const id = data.request_id
          const timer = pending.get(id)
          if (timer === undefined) return
          window.clearTimeout(timer)
          pending.delete(id)
          if (track.readyState !== 'live' || track.muted) {
            send({ type: 'screen_capture_result', request_id: id, error: 'track_unavailable' })
            return
          }
          if (typeof data.image === 'string' && data.image.startsWith('data:image/jpeg;base64,') && data.image.length <= 4 * 1024 * 1024) {
            send({ type: 'screen_capture_result', request_id: id, image: data.image })
          } else send({ type: 'screen_capture_result', request_id: id, error: 'encode_failed' })
        }
        // 元のトラックはブラウザの終了通知を受けるために保持する。
        const clone = track.clone()
        try { current.postMessage({ type: 'start', track: clone }, [clone as unknown as Transferable]) }
        catch (err) { clone.stop(); throw err }
        permissionTimer = window.setTimeout(() => { if (generation === token && starting) stop('error') }, 5000)
      } catch {
        if (generation === token) stop('error')
      }
    },
    handle(message: unknown) {
      if (!message || typeof message !== 'object') return
      const { type, request_id: id, enabled, permission_id: permissionID } = message as Record<string, unknown>
      if (type === 'screen_capture_status') {
        if (enabled === true && permissionID === generation && starting && stream) {
          window.clearTimeout(permissionTimer)
          starting = false
          onStatus('on')
        }
        return
      }
      if (type !== 'screen_capture_request' || typeof id !== 'string') return
      const current = worker
      const track = stream?.getVideoTracks()[0]
      if (!current || starting || !track || track.readyState !== 'live' || track.muted) {
        send({ type: 'screen_capture_result', request_id: id, error: 'track_unavailable' })
        return
      }
      if (pending.has(id)) return
      const timer = window.setTimeout(() => {
        pending.delete(id)
        current.postMessage({ type: 'cancel', request_id: id })
        send({ type: 'screen_capture_result', request_id: id, error: 'frame_timeout' })
      }, 5000)
      pending.set(id, timer)
      current.postMessage({ type: 'capture', request_id: id })
    },
  }
}
