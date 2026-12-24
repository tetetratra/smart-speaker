// 受信した WebRTC の音声トラックを、Web Audio の GainNode に通して再生する。音量はここで変える。
// 何を読み上げ中かといった画面の状態は扱わない（sessionReducer が受け持つ）。

export type AudioPlaybackMode = "web_audio" | "audio_element"

export type AudioOutputStatus = {
  mode: AudioPlaybackMode
  element?: string
  context: string
  volume: number
  currentTime?: number
  renderedTime?: number
  error?: "attach" | "resume" | "play"
}
export type AudioPlayer = {
  attach(stream: MediaStream): void
  // 0〜1.5 の倍率。
  volume(gain: number): void
  outputClock(): { current: number; rendered: number } | undefined
  status(): AudioOutputStatus
  setMode(mode: AudioPlaybackMode): void
  close(): void
}

export function createAudioPlayer(initialVolume: number, onError: (message: string) => void = () => {}, initialMode: AudioPlaybackMode = "web_audio"): AudioPlayer {
  let context: AudioContext | null = null
  let source: MediaStreamAudioSourceNode | null = null
  let gain: GainNode | null = null
  let volume = clampVolume(initialVolume) ?? 1
  let closed = false
  let mode = initialMode
  let stream: MediaStream | null = null
  let element: HTMLAudioElement | null = null
  let lastError: AudioOutputStatus["error"]
  const release = () => {
    if (element) {
      element.pause()
      element.srcObject = null
      element.remove()
      element = null
    }
    source?.disconnect()
    source = null
    gain?.disconnect()
    gain = null
    if (context) {
      void context.close().catch(() => {})
      context = null
    }
  }
  const attach = (incoming: MediaStream) => {
      if (closed) return
      stream = incoming
      release()
      lastError = undefined
      if (mode === "audio_element") {
        try {
          const current = document.createElement("audio")
          element = current
          current.hidden = true
          current.autoplay = true
          current.volume = Math.min(1, volume)
          current.srcObject = incoming
          document.body.appendChild(current)
          void current.play().catch(() => {
            if (!closed && element === current) {
              lastError = "play"
              onError('audio要素の再生を開始できませんでした')
            }
          })
        } catch {
          release()
          lastError = "attach"
          onError('audio要素を作成できませんでした')
        }
        return
      }
      try {
        const Context = window.AudioContext || (window as typeof window & { webkitAudioContext?: typeof AudioContext }).webkitAudioContext
        if (!Context) throw new Error('Web Audio APIを利用できません')
        // 受信トラックが届いたとき（マイクの許可を得た後）に作る。ユーザーの操作の後でないと再生を始められない端末があるため。
        const current = new Context()
        context = current
        source = current.createMediaStreamSource(incoming)
        gain = current.createGain()
        gain.gain.value = volume
        source.connect(gain)
        gain.connect(current.destination)
        if (current.state === 'suspended') {
          void current.resume().catch(() => {
            if (!closed && context === current) {
              lastError = 'resume'
              onError('音声を再生できませんでした。接続し直してください。')
            }
          })
        }
      } catch {
        release()
        lastError = 'attach'
        onError('音声を再生できませんでした。接続し直してください。')
      }
  }
  return {
    attach,
    setMode(next) {
      if (closed || mode === next) return
      mode = next
      if (stream) attach(stream)
    },
    volume(value) {
      const next = clampVolume(value)
      if (closed || next === undefined) return
      volume = next
      if (gain) gain.gain.value = volume
      if (element) element.volume = Math.min(1, volume)
    },
    status() {
      const status: AudioOutputStatus = {
        mode, context: context?.state ?? 'none', volume: mode === 'audio_element' ? Math.min(1, volume) : volume,
        currentTime: context?.currentTime,
      }
      if (element) status.element = element.paused ? "paused" : "playing"
      if (lastError) status.error = lastError
      if (context?.state === 'running' && typeof context.getOutputTimestamp === 'function') {
        try {
          status.renderedTime = context.getOutputTimestamp().contextTime
        } catch {
          // 出力時計が未対応でも他の診断値を返す。
        }
      }
      return status
    },
    outputClock() {
      if (!source || context?.state !== 'running' || volume === 0 || typeof context.getOutputTimestamp !== 'function') return undefined
      const rendered = context.getOutputTimestamp().contextTime
      if (typeof rendered !== 'number' || rendered <= 0) return undefined
      return { current: context.currentTime, rendered }
    },
    close() {
      if (closed) return
      closed = true
      stream = null
      release()
    },
  }
}

function clampVolume(value: number): number | undefined {
  if (!Number.isFinite(value)) return undefined
  return Math.max(0, Math.min(1.5, value))
}
