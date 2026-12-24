import { wsURL } from '../../shared/backend.ts'
import { createSocket, type Socket } from '../../shared/socket.ts'
import { createAudioPlayer, type AudioPlayer, type AudioOutputStatus, type AudioPlaybackMode } from './audioPlayer.ts'
import { createPeer, type Peer, type PeerAudioStatus } from './peer.ts'
import { observePlaybackEnd } from './playbackCompletion.ts'
import { isWebRTCSignal, type Display } from './protocol.ts'
import type { SessionEvent } from './sessionReducer.ts'

// 自動でつなぎ直すのは 10 回まで。待ち時間は 1 秒から倍々に延ばす。
const reconnectMaxAttempts = 10
const reconnectInitialDelayMs = 1000

export type AudioDiagnostics = { peer?: PeerAudioStatus; output?: AudioOutputStatus }
export type VoiceSession = {
  // 接続する。自動再接続を待っている間や諦めた後に呼んだら、回数を数え直してすぐ接続し直す。
  connect(): void
  // 切断し、自動再接続もやめる。何度呼んでもよく、その後また connect できる。
  disconnect(): void
  // 会話接続を使う画面のメッセージを送る。接続していなければ捨てる。
  send(message: unknown): void
  // 再生音量（倍率）を変える。接続し直しても引き継ぐ。
  setVolume(gain: number): void
  audioDiagnostics(): Promise<AudioDiagnostics>
  setAudioMode(mode: AudioPlaybackMode): void
  // 会話の音声（マイク入力と読み上げ）を受け持つ端末を選ぶ。接続していなければ何もしない。
  selectDisplay(name: string): void
  // 接続中のこの端末の名前を変える。空ならサーバーが User-Agent から作った名前に戻す。接続していなければ何もしない。
  setDisplayName(name: string): void
}

// createVoiceSession は音声接続の I/O 全体（/ws/chat のソケット・WebRTC・音声の再生）を持つ。React には依存しない。
// 画面の状態に関わる出来事とメッセージは onEvent に、受け取ったメッセージはすべて加工前のまま onRawMessage にも渡す（ログに出すため）。
// beforeConnect は、接続を試みる直前（自動でつなぎ直すときも）に呼ぶ。接続時に送る cookie を書き直すのに使う。
export function createVoiceSession(options: {
  initialVolume: number
  frontendVersion: string
  onVersionMismatch: () => void
  onEvent: (event: SessionEvent) => void
  onRawMessage: (message: unknown) => void
  beforeConnect?: () => void
}): VoiceSession {
  const { onEvent, onRawMessage, beforeConnect, frontendVersion, onVersionMismatch } = options
  let volume = options.initialVolume
  let audioMode: AudioPlaybackMode = "web_audio"
  let socket: Socket | null = null
  let peer: Peer | null = null
  let player: AudioPlayer | null = null
  let peerRetryTimer: number | undefined
  let peerRetryAttempt = 0
  let peerRetryToken = 0
  let stopPlaybackObservation: (() => void) | undefined
  const stopObservingPlayback = () => {
    stopPlaybackObservation?.()
    stopPlaybackObservation = undefined
  }

  const stopPeer = () => {
    peerRetryToken += 1
    window.clearTimeout(peerRetryTimer)
    peerRetryTimer = undefined
    stopObservingPlayback()
    peer?.stop()
    peer = null
    player?.close()
    player = null
  }
  // マイクの取得に失敗しても、ソケットは開いたままにする。閉じると、自動再接続のたびにマイクの許可を求め直すことになるため。
  const startPeer = (current: Socket) => {
    const currentPlayer = createAudioPlayer(volume, (message) => console.error(message), audioMode)
    const currentPeer = createPeer((message) => current.send(message), (stream) => currentPlayer.attach(stream), (state) => {
      if (peer !== currentPeer || socket !== current) return
      if (state === 'connected') {
        peerRetryAttempt = 0
        return
      }
      if (state !== 'failed') return
      // WebSocketと画面は正常な場合がある。音声接続だけを同じソケットで作り直す。
      // 端末選択をやり直さず、既存の再接続と同じ上限・間隔を使う。
      stopPeer()
      onEvent({ type: 'mic_failed' })
      peerRetryAttempt += 1
      if (peerRetryAttempt > reconnectMaxAttempts) return
      const delay = reconnectInitialDelayMs * 2 ** (peerRetryAttempt - 1)
      const token = peerRetryToken
      peerRetryTimer = window.setTimeout(() => {
        if (socket !== current || peerRetryToken !== token) return
        peerRetryTimer = undefined
        startPeer(current)
      }, delay)
    })
    player = currentPlayer
    peer = currentPeer
    void currentPeer.start().then((ok) => {
      if (peer !== currentPeer) return
      if (ok) {
        onEvent({ type: 'mic_ready' })
        return
      }
      stopPeer()
      onEvent({ type: 'mic_failed' })
    })
  }

  return {
    connect() {
      socket?.close()
      stopPeer()
      // 接続ごとに一度だけ選ぶ。他端末へ切り替えられた後は奪い返さない。
      let selectSelf = true
      let versionChecked = false
      const current: Socket = createSocket(wsURL('/ws/chat'), {
        onConnecting: () => {
          selectSelf = true
          versionChecked = false
          peerRetryAttempt = 0
          beforeConnect?.()
          onEvent({ type: 'connecting' })
        },
        onMessage: (message) => {
          onRawMessage(message)
          if (message?.type === 'frontend_version' && typeof message.version === 'string') {
            if (versionChecked) return
            versionChecked = true
            // 開発用 Vite は ID を持たず、ビルド済み画面だけを更新対象にする。
            if (frontendVersion && message.version !== frontendVersion) {
              current.close()
              onVersionMismatch()
              return
            }
            onEvent({ type: 'open' })
            startPeer(current)
            return
          }
          if (selectSelf && message?.type === 'displays' && Array.isArray(message.displays)) {
            const self = (message.displays as Display[]).find((display) => display.self)
            if (self) {
              selectSelf = false
              if (!self.active) current.send({ type: 'select_display', name: self.name })
            }
          }
          if (message?.type === 'playback_stop') stopObservingPlayback()
          if (message?.type === 'playback_marker') {
            stopObservingPlayback()
            const { playback_id: id, ssrc, rtp_timestamp: timestamp } = message
            const markedPeer = peer
            const markedPlayer = player
            if (markedPeer && markedPlayer && typeof id === 'string' && typeof ssrc === 'number' && typeof timestamp === 'number') {
              stopPlaybackObservation = observePlaybackEnd({
                trackReceived: () => markedPeer.hasPlaybackFrame(ssrc, timestamp),
                clock: () => markedPlayer.outputClock(),
                acknowledge: () => current.send({ type: 'playback_ack', playback_id: id }),
              })
            }
            return
          }
          if (message && typeof message === 'object' && isWebRTCSignal(message)) {
            void peer?.handleSignal(message)
            return
          }
          onEvent({ type: 'message', message })
        },
        onClose: () => {
          stopPeer()
          onEvent({ type: 'closed' })
        },
        retryDelay: (attempt) => {
          if (attempt > reconnectMaxAttempts) return undefined
          const delay = reconnectInitialDelayMs * 2 ** (attempt - 1)
          console.log(`[ws reconnect] attempt ${attempt}/${reconnectMaxAttempts} in ${delay}ms`)
          return delay
        },
      })
      socket = current
    },
    disconnect() {
      socket?.close()
      socket = null
      stopPeer()
      onEvent({ type: 'disconnected' })
    },
    send(message) {
      socket?.send(message)
    },
    setVolume(gain) {
      volume = gain
      player?.volume(gain)
    },
    setAudioMode(mode) {
      audioMode = mode
      stopObservingPlayback()
      player?.setMode(mode)
    },
    async audioDiagnostics() {
      const currentPeer = peer
      const currentPlayer = player
      const peerStatus = await currentPeer?.audioStatus()
      if (peer !== currentPeer || player !== currentPlayer) return {}
      return { peer: peerStatus, output: currentPlayer?.status() }
    },
    selectDisplay(name) {
      socket?.send({ type: 'select_display', name, manual: true })
    },
    setDisplayName(name) {
      socket?.send({ type: 'set_display_name', name })
    },
  }
}
