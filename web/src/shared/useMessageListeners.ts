import { useCallback, useRef } from 'react'

type Message = Record<string, unknown>
type Listener = (message: Message) => void

export type ScreenConnection = {
  connected: boolean
  listen: (type: string, handler: Listener) => () => void
  send: (message: unknown) => void
}

// 既存の会話接続が受け取ったメッセージを、型名で画面の処理に振り分ける。
export function useMessageListeners() {
  const listeners = useRef(new Map<string, Set<Listener>>())
  const listen: ScreenConnection['listen'] = useCallback((type, handler) => {
    const group = listeners.current.get(type) ?? new Set<Listener>()
    listeners.current.set(type, group)
    group.add(handler)
    return () => {
      group.delete(handler)
      if (group.size === 0) listeners.current.delete(type)
    }
  }, [])
  const receive = useCallback((data: unknown) => {
    if (data === null || typeof data !== 'object') return
    const message = data as Message
    if (typeof message.type !== 'string') return
    for (const listener of listeners.current.get(message.type) ?? []) listener(message)
  }, [])
  return { listen, receive }
}
