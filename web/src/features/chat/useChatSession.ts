import { useCallback, useEffect, useRef, useState } from 'react'
import { wsURL } from '../../shared/backend'
import { createSocket, type Socket } from '../../shared/socket'
import type { ConversationRecord } from '../conversation/protocol'
import { mergeRecords } from './timeline'

export type ChatConnection = 'connecting' | 'online' | 'offline'

// useChatSession は、チャット画面の /ws/chat の接続を持つ。WebRTC は使わないので、音声の端末には載らない。
// 開くたびに（つなぎ直したときも）会話履歴を読み込み直し、その後は届いた記録を足していく。
export function useChatSession(): {
  connection: ChatConnection
  records: Map<string, ConversationRecord>
  send: (text: string) => void
  stop: () => void
} {
  const [connection, setConnection] = useState<ChatConnection>('connecting')
  const [records, setRecords] = useState<Map<string, ConversationRecord>>(new Map())
  const socketRef = useRef<Socket | null>(null)

  useEffect(() => {
    const socket = createSocket(wsURL('/ws/chat'), {
      onConnecting: () => setConnection('connecting'),
      onOpen: () => {
        setConnection('online')
        socket.send({ type: 'load_history' })
      },
      onMessage: (message: { type?: string; records?: unknown }) => {
        if (!Array.isArray(message?.records)) return
        const received = message.records as ConversationRecord[]
        if (message.type === 'conversation_history') setRecords(mergeRecords(new Map(), received))
        if (message.type === 'conversation_records') setRecords(current => mergeRecords(current, received))
      },
      onClose: () => setConnection('offline'),
      // スマホで画面を閉じている間に切れることが多いので、諦めずにつなぎ直す。
      retryDelay: (attempt) => Math.min(1000 * 2 ** (attempt - 1), 10000),
    })
    socketRef.current = socket
    return () => {
      socket.close()
      socketRef.current = null
    }
  }, [])

  const send = useCallback((text: string) => socketRef.current?.send({ type: 'chat_input', text }), [])
  const stop = useCallback(() => socketRef.current?.send({ type: 'chat_stop' }), [])
  return { connection, records, send, stop }
}
