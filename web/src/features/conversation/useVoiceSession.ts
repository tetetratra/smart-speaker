import { useCallback, useEffect, useLayoutEffect, useReducer, useRef, useState } from 'react'
import { createVoiceSession, type VoiceSession } from './voiceSession'
import { initialSessionState, sessionReducer, type SessionState } from './sessionReducer'
import { readDisplayName, refreshDisplayNameCookie, refreshDeviceKeyCookie } from '../display/displayName'
import { requestedAudioSource, watchExtensionAudio, type AudioSource } from './extensionAudio'
import { createScreenCapture, createCameraCapture, safariCaptureSupported, cameraCaptureSupported, type CaptureStatus } from '../screencapture/capture'

declare const __FRONTEND_VERSION__: string

// useVoiceSession は音声接続（createVoiceSession）を持ち、その出来事から画面に出す会話の状態を作る。
// initialVolume は初期の再生音量の倍率。onRawMessage には受け取ったメッセージを加工前のまま渡す。
export function useVoiceSession(initialVolume: number, onRawMessage: (message: unknown) => void, audioEnabled = true): {
  state: SessionState
  captureStatus: CaptureStatus
  cameraStatus: CaptureStatus
  startCamera: () => void
  stopCamera: () => void
  startCapture: () => void
  stopCapture: () => void
  connect: () => void
  send: (message: unknown) => void
  setVolume: (gain: number) => void
  disconnect: () => void
  selectDisplay: (name: string) => void
  setDisplayName: (name: string) => void
} {
  const [state, dispatch] = useReducer(sessionReducer, undefined, () => ({ ...initialSessionState(), audioSource: audioEnabled ? 'checking' as const : 'disabled' as const }))
  const sessionRef = useRef<VoiceSession | null>(null)
  const captureRef = useRef<ReturnType<typeof createScreenCapture> | null>(null)
  const cameraRef = useRef<ReturnType<typeof createCameraCapture> | null>(null)
  const [cameraStatus, setCameraStatus] = useState<CaptureStatus>(()=>cameraCaptureSupported(navigator.mediaDevices?.getUserMedia)?'off':'unsupported')
  const [captureStatus, setCaptureStatus] = useState<CaptureStatus>(() => safariCaptureSupported(navigator.userAgent, navigator.mediaDevices?.getDisplayMedia) ? 'off' : 'unsupported')
  // 最新のものを ref 経由で呼び、セッションを作り直さない。
  const onRawMessageRef = useRef(onRawMessage)
  onRawMessageRef.current = onRawMessage
  const volumeRef = useRef(initialVolume)
  const audioEnabledRef = useRef(audioEnabled)
  const extensionSourceRef = useRef<AudioSource>('checking')
  useLayoutEffect(() => {
    audioEnabledRef.current = audioEnabled
    sessionRef.current?.setAudioSource(requestedAudioSource(extensionSourceRef.current, audioEnabled))
  }, [audioEnabled])

  useEffect(() => {
    const extensionAudio = watchExtensionAudio(source => {
      extensionSourceRef.current = source
      sessionRef.current?.setAudioSource(requestedAudioSource(source, audioEnabledRef.current))
    })
    extensionSourceRef.current = extensionAudio.initial
    const capture = createScreenCapture(message => sessionRef.current?.send(message), setCaptureStatus)
    captureRef.current = capture
    const camera = createCameraCapture(message => sessionRef.current?.send(message), setCameraStatus)
    cameraRef.current = camera
    const stopCaptureSources=()=>{capture.stop();camera.suspend()}
    const session = createVoiceSession({
      audioSource: requestedAudioSource(extensionAudio.initial, audioEnabledRef.current),
      initialVolume: volumeRef.current,
      frontendVersion: __FRONTEND_VERSION__,
      onVersionMismatch: () => window.location.reload(),
      onEvent: event => { dispatch({ ...event, receivedAt: Date.now() }); if (event.type === 'open') { identified = undefined; identify(); void camera.restore() } },
      onRawMessage: (message) => { capture.handle(message); camera.handle(message); onRawMessageRef.current(message) },
      onConnectionEnd: stopCaptureSources,
      beforeConnect: () => { refreshDisplayNameCookie(); refreshDeviceKeyCookie() },
    })
    sessionRef.current = session
    let identified: string | undefined
    const identify = () => {
      const key = document.getElementById('smart-speaker-extension')?.dataset.speakerDeviceKey
      if (key && key !== identified) { identified = key; session.send({ type: 'identify_device', device_id: key, name: readDisplayName() }) }
    }
    const identityObserver = new MutationObserver(identify)
    identityObserver.observe(document.documentElement, { subtree:true, childList:true, attributes:true, attributeFilter:['data-speaker-device-key'] })
    const onPageHide = () => { capture.stop(); camera.suspend(true) }
    window.addEventListener("pagehide", onPageHide)
    session.connect()
    return () => {
      window.removeEventListener("pagehide", onPageHide)
      identityObserver.disconnect()
      extensionAudio.stop()
      onPageHide()
      session.disconnect()
      sessionRef.current = null
      captureRef.current = null
      cameraRef.current = null
    }
  }, [])

  const send = useCallback((message: unknown) => sessionRef.current?.send(message), [])
  const setVolume = useCallback((gain: number) => {
    volumeRef.current = gain
    sessionRef.current?.setVolume(gain)
  }, [])

  // 新しい発話や読み上げで期限を更新し、発話中・再生中は止める。
  const { utterance, speech, waitingForResponse, bubbleEvents, bubbleExpiresAt } = state
  useEffect(() => {
    if (bubbleExpiresAt === undefined) return
    const bubble = { utterance, speech, waitingForResponse, bubbleEvents, bubbleExpiresAt }
    const timer = window.setTimeout(() => dispatch({ type: 'bubble_timeout', bubble, receivedAt: Date.now() }), Math.max(0, bubbleExpiresAt - Date.now()))
    return () => window.clearTimeout(timer)
  }, [utterance, speech, waitingForResponse, bubbleEvents, bubbleExpiresAt])

  const connect = useCallback(() => sessionRef.current?.connect(), [])
  const disconnect = useCallback(() => { cameraRef.current?.stop(); sessionRef.current?.disconnect() }, [])
  const selectDisplay = useCallback((name: string) => sessionRef.current?.selectDisplay(name), [])
  const setDisplayName = useCallback((name: string) => sessionRef.current?.setDisplayName(name), [])
  const startCapture = useCallback(() => { void captureRef.current?.start() }, [])
  const stopCapture = useCallback(() => captureRef.current?.stop(), [])
  const startCamera = useCallback(() => {void cameraRef.current?.start()}, [])
  const stopCamera = useCallback(()=>cameraRef.current?.stop(),[])
  return { state, connect, disconnect, send, setVolume, selectDisplay, setDisplayName, captureStatus, startCapture, stopCapture, cameraStatus, startCamera, stopCamera }
}
