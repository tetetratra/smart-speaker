import { useCallback, useEffect, useRef, useState } from 'react'
import { apiURL } from '../../shared/backend'

export type VoiceInputState = 'idle' | 'recording' | 'transcribing'

// useVoiceInput は、チャットの音声入力。ボタンで録音を始め、もう一度押すと止めてサーバーで文字に起こす。
// 起こした文は onText に渡す（送信はせず、入力欄に足して確かめてから送ってもらう）。
// 録音中だけマイクを使い、止めたらすぐ手放す。
export function useVoiceInput(onText: (text: string) => void): {
  state: VoiceInputState
  error: string
  toggle: () => void
} {
  const [state, setState] = useState<VoiceInputState>('idle')
  const [error, setError] = useState('')
  const recorderRef = useRef<MediaRecorder | null>(null)
  // マイクの許可を待っている間に、もう一度押されて録音を2つ始めないようにする。
  const startingRef = useRef(false)
  const onTextRef = useRef(onText)
  onTextRef.current = onText

  // 画面を閉じたら録音もやめる。
  useEffect(() => () => {
    const recorder = recorderRef.current
    recorderRef.current = null
    if (recorder && recorder.state !== 'inactive') {
      recorder.ondataavailable = null
      recorder.onstop = null
      recorder.stop()
      recorder.stream.getTracks().forEach(track => track.stop())
    }
  }, [])

  const start = useCallback(async () => {
    if (startingRef.current) return
    startingRef.current = true
    setError('')
    let stream: MediaStream
    try {
      stream = await navigator.mediaDevices.getUserMedia({ audio: true })
    } catch {
      setError('マイクを使えませんでした')
      return
    } finally {
      startingRef.current = false
    }
    const recorder = new MediaRecorder(stream)
    const chunks: Blob[] = []
    recorder.ondataavailable = event => { if (event.data.size > 0) chunks.push(event.data) }
    recorder.onstop = () => {
      stream.getTracks().forEach(track => track.stop())
      recorderRef.current = null
      const audio = new Blob(chunks, { type: recorder.mimeType })
      if (audio.size === 0) {
        setState('idle')
        return
      }
      setState('transcribing')
      transcribe(audio)
        .then(text => { if (text) onTextRef.current(text) })
        .catch((err: unknown) => setError(err instanceof Error ? err.message : '文字に起こせませんでした'))
        .finally(() => setState('idle'))
    }
    recorderRef.current = recorder
    recorder.start()
    setState('recording')
  }, [])

  const toggle = useCallback(() => {
    if (state === 'recording') recorderRef.current?.stop()
    if (state === 'idle') void start()
  }, [state, start])

  return { state, error, toggle }
}

// transcribe は、録音をサーバーの /api/transcribe へ送り、起こした文を返す。
async function transcribe(audio: Blob): Promise<string> {
  const form = new FormData()
  // 文字起こしの API は拡張子で形式を見分けるので、録音の形式（Chrome は webm、iOS の Safari は mp4）に合わせる。
  form.append('file', audio, audio.type.includes('mp4') ? 'voice.mp4' : 'voice.webm')
  let response: Response
  try {
    response = await fetch(apiURL('/api/transcribe'), { method: 'POST', body: form })
  } catch {
    throw new Error('文字に起こせませんでした')
  }
  if (!response.ok) throw new Error(`文字に起こせませんでした (${response.status})`)
  const body = await response.json() as { text?: unknown }
  return typeof body.text === 'string' ? body.text.trim() : ''
}
