import React, { useLayoutEffect, useRef, useState } from 'react'
import { requestJSON } from '../../shared/backend'
import './TextMessageForm.css'

type Attachment = { name: string; url: string; size: number }

function readImage(file: File): Promise<Attachment> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve({ name: file.name, url: String(reader.result), size: file.size })
    reader.onerror = () => reject(new Error('画像を読み込めませんでした'))
    reader.readAsDataURL(file)
  })
}

export function TextMessageForm({ multiline = false, micButton }: { multiline?: boolean; micButton?: React.ReactNode } = {}) {
  const [text, setText] = useState('')
  const [images, setImages] = useState<Attachment[]>([])
  const [reading, setReading] = useState(false)
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')
  const fileInput = useRef<HTMLInputElement>(null)
  const textarea = useRef<HTMLTextAreaElement>(null)
  useLayoutEffect(() => {
    const element = textarea.current
    if (!element) return
    const resize = () => {
      element.style.height = 'auto'
      element.style.height = `${element.scrollHeight}px`
    }
    resize()
    window.addEventListener('resize', resize)
    return () => window.removeEventListener('resize', resize)
  }, [text, multiline])

  const attach = async (files: File[]) => {
    setError('')
    if (files.some(file => !['image/jpeg', 'image/png', 'image/webp'].includes(file.type))) {
      setError('JPEG・PNG・WebPの画像を選んでください')
      return
    }
    if ([...images, ...files].reduce((sum, image) => sum + image.size, 0) > 20 * 1024 * 1024) {
      setError('画像は合計20MB以内で添付してください')
      return
    }
    setReading(true)
    try {
      const added = await Promise.all(files.map(readImage))
      setImages(previous => [...previous, ...added])
    } catch (err) {
      setError(err instanceof Error ? err.message : '画像を読み込めませんでした')
    } finally {
      setReading(false)
    }
  }

  const canSubmit = !reading && !sending && (text.trim() !== '' || images.length > 0)

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    if (!canSubmit) return
    setSending(true)
    setError('')
    try {
      await requestJSON('/api/conversation/user', '送信できませんでした', { method: 'POST', body: { text, images: images.map(image => image.url), model_should_respond: text.trim() !== '' } })
      setText('')
      setImages([])
    } catch (err) {
      setError(err instanceof Error ? err.message : '送信できませんでした')
    } finally {
      setSending(false)
    }
  }

  return (
    <form className={`text-message-form${multiline ? ' text-message-multiline' : ''}`} onSubmit={submit}>
      <input ref={fileInput} type="file" accept="image/jpeg,image/png,image/webp" multiple hidden
        aria-label="添付する画像" disabled={sending || reading}
        onChange={event => {
          const files = Array.from(event.target.files ?? [])
          event.target.value = ''
          void attach(files)
        }}
      />
      <button type="button" className="text-message-attach" aria-label="画像を添付" disabled={sending || reading}
        onClick={() => fileInput.current?.click()}>
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          {multiline ? <path d="M12 5v14M5 12h14" /> : <>
            <rect x="3" y="3" width="18" height="18" rx="2" />
            <circle cx="8.5" cy="8.5" r="1.5" />
            <path d="m21 15-5-5L5 21" />
          </>}
        </svg>
      </button>
      {multiline ? <textarea ref={textarea} rows={1} aria-label="AIに伝えたいこと" placeholder="メッセージを入力"
        value={text} disabled={sending || reading} onChange={event => { setText(event.target.value); setError('') }} /> : <input
        type="text"
        aria-label="AIに伝えたいこと"
        value={text}
        disabled={sending || reading}
        onKeyDown={event => {
          // 日本語変換を確定するEnterでは、フォームを送信しない。
          if (event.key === 'Enter' && (event.nativeEvent.isComposing || event.keyCode === 229)) event.preventDefault()
        }}
        onChange={event => { setText(event.target.value); setError('') }}
      />}
      {micButton}
      <button type="submit" aria-label="送信" aria-busy={sending} disabled={!canSubmit}>
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M12 19V5M5 12l7-7 7 7" />
        </svg>
      </button>
      {images.length > 0 && <div className="text-message-images" aria-label="添付画像">
        {images.map((image, index) => <div className="text-message-image" key={index}>
          <img src={image.url} alt={image.name} />
          <button type="button" aria-label={`${image.name}の添付を取り消す`} disabled={sending || reading}
            onClick={() => { setImages(previous => previous.filter((_, i) => i !== index)); setError('') }}>×</button>
        </div>)}
      </div>}
      {error && <div className="error-banner" role="alert">{error}</div>}
      <span className="text-message-status" role="status">{reading ? '画像を読み込んでいます' : ''}</span>
    </form>
  )
}
