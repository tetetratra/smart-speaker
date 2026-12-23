import React, { useEffect, useReducer } from 'react'
import type { ScreenConnection } from '../../shared/useMessageListeners'
import { eventToastDurationMs, eventToastReducer } from './eventToasts'
import './ConversationToasts.css'

// 履歴取得とは分け、会話接続に新しく届いた記録の見出しだけを通知する。
export function ConversationToasts({ listen }: { listen: ScreenConnection['listen'] }) {
  const [queue, dispatch] = useReducer(eventToastReducer, [])
  const current = queue[0]
  useEffect(() => listen('conversation_records', message => {
    if (Array.isArray(message.records)) dispatch({ type: 'records', records: message.records })
  }), [listen])
  useEffect(() => {
    if (!current) return
    const timer = window.setTimeout(() => dispatch({ type: 'dismiss', id: current.id }), eventToastDurationMs)
    return () => window.clearTimeout(timer)
  }, [current])

  return <div className="conversation-toasts" role="status" aria-live="polite" aria-atomic="true">
    {current && <div className="conversation-toast" key={current.id}>
      <div className="conversation-toast-title">{current.title}</div>
      <button type="button" className="conversation-toast-close" aria-label="通知を閉じる"
        onClick={() => dispatch({ type: 'dismiss', id: current.id })}>×</button>
    </div>}
  </div>
}
