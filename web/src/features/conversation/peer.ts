import type { WebRTCSignalMessage } from './protocol.ts'

// WebRTC の接続。マイクを取ってサーバーへ送り、サーバーからの読み上げ音声を受け取る。
// offer・answer・ICE の候補は、/ws/chat のソケットを通してやり取りする。
export type PeerAudioStatus = {
  connection: string
  ice: string
  track: string
  packetsSent?: number
  microphoneEnergy?: number
  packetsReceived?: number
  totalSamplesReceived?: number
  totalAudioEnergy?: number
}

export type Peer = {
  // マイクを取り、offer を送る。始められたら true を返す。途中で stop されたら false を返す。
  start(): Promise<boolean>
  // サーバーから届いた answer と ICE の候補を反映する。
  handleSignal(message: WebRTCSignalMessage): Promise<void>
  hasPlaybackFrame(ssrc: number, timestamp: number): boolean
  audioStatus(): Promise<PeerAudioStatus>
  stop(): void
}

export function createPeer(send: (message: unknown) => void, onTrack: (stream: MediaStream) => void, onState: (state: RTCPeerConnectionState) => void = () => {}): Peer {
  const connection = new RTCPeerConnection()
  let microphone: MediaStream | null = null
  let receiver: RTCRtpReceiver | undefined
  // answer（remoteDescription）より先に届いた ICE の候補は、answer を反映してから足す。
  let pendingICE: RTCIceCandidateInit[] = []
  let stopped = false
  let audioSession: { type: string } | undefined
  let previousAudioSessionType: string | undefined

  connection.onconnectionstatechange = () => {
    if (!stopped) onState(connection.connectionState)
  }
  // 古いWebViewでもICEの最終失敗を検知する。短い disconnected はそのまま回復を待つ。
  connection.oniceconnectionstatechange = () => {
    if (!stopped && connection.iceConnectionState === 'failed') onState('failed')
  }
  connection.onicecandidate = (event) => {
    if (event.candidate) send({ type: 'webrtc.ice', candidate: event.candidate.toJSON() })
  }
  connection.ontrack = (event) => {
    if (stopped || event.track.kind !== 'audio') return
    receiver = event.receiver
    onTrack(event.streams[0] ?? new MediaStream([event.track]))
  }

  const stop = () => {
    if (stopped) return
    stopped = true
    connection.onicecandidate = null
    connection.ontrack = null
    connection.onconnectionstatechange = null
    connection.oniceconnectionstatechange = null
    connection.close()
    microphone?.getTracks().forEach((track) => track.stop())
    microphone = null
    // Safariで通話用の音声セッションを指定した場合も、マイクと同時に解除する。
    try {
      if (audioSession?.type === 'play-and-record' && previousAudioSessionType !== undefined) audioSession.type = previousAudioSessionType
    } catch { /* 非対応・失効した音声セッションはマイク停止を妨げない。 */ }
    pendingICE = []
    receiver = undefined
  }

  return {
    async start() {
      try {
        // 音声通話として扱うようブラウザに伝える。対応ブラウザでのみ、マイク取得前に設定する。
        audioSession = (navigator as Navigator & { audioSession?: { type: string } }).audioSession
        if (audioSession) {
          previousAudioSessionType = audioSession.type
          audioSession.type = 'play-and-record'
        }
        const stream = await navigator.mediaDevices.getUserMedia({
          audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
        })
        if (stopped) {
          stream.getTracks().forEach((track) => track.stop())
          return false
        }
        microphone = stream
        const track = stream.getAudioTracks()[0]
        if (!track) throw new Error('マイクトラックを取得できませんでした')
        connection.addTrack(track, stream)
        const offer = await connection.createOffer()
        await connection.setLocalDescription(offer)
        if (stopped) return false
        send({ type: 'webrtc.offer', sdp: offer.sdp })
        return true
      } catch (err) {
        if (!stopped) console.error('WebRTC を始められませんでした', err)
        stop()
        return false
      }
    },
    async handleSignal(message) {
      if (stopped) return
      try {
        if (message.type === 'webrtc.answer') {
          if (!message.sdp) return
          await connection.setRemoteDescription({ type: 'answer', sdp: String(message.sdp) })
          const pending = pendingICE
          pendingICE = []
          for (const candidate of pending) await connection.addIceCandidate(candidate)
          return
        }
        if (!message.candidate) return
        if (!connection.remoteDescription) {
          pendingICE.push(message.candidate)
          return
        }
        await connection.addIceCandidate(message.candidate)
      } catch (err) {
        // 反映の途中で stop された場合は、閉じた接続への操作で失敗するだけなので出さない。
        if (!stopped) console.error(`WebRTC の ${message.type} を反映できませんでした`, err)
      }
    },
    async audioStatus() {
      const track = receiver?.track
      const status: PeerAudioStatus = {
        connection: connection.connectionState ?? 'unknown',
        ice: connection.iceConnectionState ?? 'unknown',
        track: track ? (track.muted ? 'muted' : track.readyState) : 'none',
      }
      try {
        const reports = await connection.getStats()
        reports?.forEach(report => {
          if ((report.kind ?? report.mediaType) !== 'audio') return
          if (report.type === 'outbound-rtp' && Number.isFinite(report.packetsSent)) {
            status.packetsSent = (status.packetsSent ?? 0) + report.packetsSent
          }
          if (report.type === 'media-source' && Number.isFinite(report.totalAudioEnergy)) {
            status.microphoneEnergy = (status.microphoneEnergy ?? 0) + report.totalAudioEnergy
          }
          if (report.type !== 'inbound-rtp') return
          for (const key of ['packetsReceived', 'totalSamplesReceived', 'totalAudioEnergy'] as const) {
            if (typeof report[key] === 'number' && Number.isFinite(report[key])) {
              status[key] = (status[key] ?? 0) + report[key]
            }
          }
        })
      } catch {
        // 未対応・切断後の統計は未知。0で補わない。
      }
      return status
    },
    hasPlaybackFrame(ssrc, timestamp) {
      if (stopped || connection.connectionState !== 'connected' || typeof receiver?.getSynchronizationSources !== 'function') return false
      return receiver.getSynchronizationSources().some((source) => source.source === ssrc && source.rtpTimestamp === timestamp)
    },
    stop,
  }
}
