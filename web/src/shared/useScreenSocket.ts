import { useEffect, useMemo, useRef } from 'react'
import { wsURL } from './backend'
import { createSocket, type Socket } from './socket'

type Message = { type?: string; mode?: string; error?: string; resource?: string; available?: boolean }
type Listener = (message: Message | null) => void
export type WatchResource = (resource: string, changed: (available: boolean) => void) => () => void

// 全画面で使っているテーマの接続を共有する。音声やマイクの接続状態には依存しない。
export function useScreenSocket() {
  const socket = useRef<Socket | null>(null)
  const active = useRef<{ resource: string; changed: (available: boolean) => void }>()
  const listeners = useMemo(() => new Set<Listener>(), [])
  useEffect(() => {
    socket.current = createSocket(wsURL('/ws/theme'), {
      onOpen: () => {
        if (active.current) socket.current?.send({ type: 'watch_resource', resource: active.current.resource })
      },
      onMessage: (message: Message) => {
        if (!message) return
        if (message.type === 'resource_update' && active.current && message.resource === active.current.resource && typeof message.available === 'boolean') {
          active.current.changed(message.available)
        } else {
          for (const listen of listeners) listen(message)
        }
      },
      onClose: () => {
        active.current?.changed(false)
        for (const listen of listeners) listen(null)
      },
      retryDelay: () => 2000,
    })
    return () => { socket.current?.close(); socket.current = null }
  }, [listeners])
  return useMemo(() => ({
    send: (message: unknown) => socket.current?.send(message),
    listen: (listener: Listener) => { listeners.add(listener); return () => { listeners.delete(listener) } },
    watch: ((resource, changed) => {
      active.current = { resource, changed }
      socket.current?.send({ type: 'watch_resource', resource })
      return () => {
        active.current = undefined
        socket.current?.send({ type: 'watch_resource', resource: '' })
      }
    }) as WatchResource,
  }), [listeners])
}
