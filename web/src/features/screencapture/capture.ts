export type CaptureStatus = 'unsupported' | 'off' | 'starting' | 'on' | 'error'

export function safariCaptureSupported(userAgent: string, getDisplayMedia: unknown) {
  return typeof getDisplayMedia === 'function'
    && /AppleWebKit\//.test(userAgent) && /Safari\//.test(userAgent) && /Version\//.test(userAgent)
    && !/(Chrome\/|Chromium\/|CriOS\/|FxiOS\/|EdgiOS\/|Edg\/|OPiOS\/|OPR\/|Android)/.test(userAgent)
}

// ブラウザの許可と画面共有は接続中のタブにのみ有効。自動的な再許可はしない。
export function createScreenCapture(send: (message: unknown) => void, onStatus: (status: CaptureStatus) => void) {
  let stream: MediaStream | undefined
  let video: HTMLVideoElement | undefined
  let generation = 0
  let starting = false
  let permissionTimer: number | undefined
  const pending = new Set<() => void>()
  const supported = safariCaptureSupported(navigator.userAgent, navigator.mediaDevices?.getDisplayMedia)

  const stop = (status: CaptureStatus = 'off') => {
    const active = starting || !!stream
    generation++
    starting = false
    window.clearTimeout(permissionTimer)
    for (const cancel of pending) cancel()
    pending.clear()
    stream?.getTracks().forEach(track => track.stop())
    stream = undefined
    if (video) {
      video.pause()
      video.srcObject = null
      video.remove()
      video = undefined
    }
    if (supported && active) send({ type: 'screen_capture_permission', enabled: false, permission_id: generation })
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
        track.addEventListener('ended', () => {
          if (generation === token) stop()
        }, { once: true })
        const element = document.createElement('video')
        video = element
        element.muted = true
        element.playsInline = true
        element.autoplay = true
        // 映像を画面に重ねない。映像自体をサーバーへ送ることもしない。
        element.setAttribute('aria-hidden', 'true')
        element.style.cssText = 'position:fixed;width:1px;height:1px;opacity:0;pointer-events:none;bottom:0;left:0'
        document.body.append(element)
        element.srcObject = captured
        await element.play()
        if (generation !== token) return
        if (track.readyState !== 'live' || typeof element.requestVideoFrameCallback !== 'function') throw new Error('画面共有の新しいフレームを取得できません')
        send({ type: 'screen_capture_permission', enabled: true, permission_id: token })
        permissionTimer = window.setTimeout(() => { if (generation === token && starting) stop('error') }, 3000)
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
      const target = video
      const track = stream?.getVideoTracks()[0]
      const error = () => send({ type: 'screen_capture_result', request_id: id, error: '画面キャプチャを取得できませんでした' })
      if (!target || starting || !track || track.readyState !== 'live' || track.muted) {
        error()
        return
      }
      const token = generation
      let callback: number
      let timer: number
      const cancel = () => {
        target.cancelVideoFrameCallback(callback)
        window.clearTimeout(timer)
        pending.delete(cancel)
      }
      // 要求を受けた後の新しいフレームを1枚だけ使う。タイムアウト時に古い画像を返さない。
      callback = target.requestVideoFrameCallback(() => {
        cancel()
        if (token !== generation || target !== video || track.readyState !== 'live' || track.muted) {
          error()
          return
        }
        const canvas = document.createElement('canvas')
        try {
          const scale = Math.min(1, 1920 / Math.max(target.videoWidth, target.videoHeight))
          canvas.width = Math.round(target.videoWidth * scale)
          canvas.height = Math.round(target.videoHeight * scale)
          const context = canvas.getContext('2d')
          if (!context || !canvas.width || !canvas.height) throw new Error('映像がありません')
          context.drawImage(target, 0, 0, canvas.width, canvas.height)
          const image = canvas.toDataURL('image/jpeg', 0.85)
          if (!image.startsWith('data:image/jpeg;base64,') || image.length > 4 * 1024 * 1024) throw new Error('画像の形式またはサイズが不正です')
          send({ type: 'screen_capture_result', request_id: id, image })
        } catch {
          error()
        } finally {
          canvas.width = canvas.height = 0
        }
      })
      timer = window.setTimeout(() => {
        cancel()
        error()
      }, 5000)
      pending.add(cancel)
    },
  }
}
