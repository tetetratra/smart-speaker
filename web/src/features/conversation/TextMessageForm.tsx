import React, { useState } from 'react'
import { requestJSON } from '../../shared/backend'
import './TextMessageForm.css'

export function TextMessageForm() {
  const [text, setText] = useState('')
  const [sending, setSending] = useState(false)
  const [sent, setSent] = useState(false)
  const [error, setError] = useState('')

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    if (sending || !text.trim()) return
    setSending(true)
    setSent(false)
    setError('')
    try {
      await requestJSON('/api/conversation/user', '送信できませんでした', { method: 'POST', body: { text } })
      setText('')
      setSent(true)
    } catch (err) {
      setError(err instanceof Error ? err.message : '送信できませんでした')
    } finally {
      setSending(false)
    }
  }

  return (
    <form className="text-message-form" onSubmit={submit}>
      <input
        type="text"
        aria-label="AIに伝えたいこと"
        placeholder="AIに伝えたいことを入力"
        value={text}
        disabled={sending}
        onKeyDown={event => {
          // 日本語変換を確定するEnterでは、フォームを送信しない。
          if (event.key === 'Enter' && (event.nativeEvent.isComposing || event.keyCode === 229)) event.preventDefault()
        }}
        onChange={event => { setText(event.target.value); setSent(false); setError('') }}
      />
      <button type="submit" aria-label="送信" aria-busy={sending} disabled={sending || !text.trim()}>
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M12 19V5M5 12l7-7 7 7" />
        </svg>
      </button>
      {error && <div className="error-banner" role="alert">{error}</div>}
      <span className="text-message-status" role="status">{sent ? '送信しました' : ''}</span>
    </form>
  )
}
