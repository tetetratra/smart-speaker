import React, { useEffect, useState } from 'react'
import { BoardArea } from '../features/whiteboard/Whiteboard'
import { useWhiteboard } from '../features/whiteboard/useWhiteboard'
import { useTheme } from '../features/theme/useTheme'
import { useMessageListeners } from '../shared/useMessageListeners'
import { createSocket } from '../shared/socket'
import { wsURL } from '../shared/backend'
import './WhiteboardScreen.css'

declare const __FRONTEND_VERSION__: string

// 表示専用画面は会話端末として登録せず、既存の画面通知だけを購読する。
export function WhiteboardScreen() {
  const { listen, receive } = useMessageListeners()
  const [connected, setConnected] = useState(false)
  const board = useWhiteboard(listen, 'whiteboard')
  const widget = useWhiteboard(listen, 'widget')
  const theme = useTheme({ listen, connected, send: () => {} })

  useEffect(() => {
    const socket = createSocket(wsURL('/ws/chat'), {
      onOpen: () => setConnected(true),
      onClose: () => setConnected(false),
      onMessage: (message) => {
        if (message?.type === 'frontend_version' && typeof message.version === 'string'
          && __FRONTEND_VERSION__ && message.version !== __FRONTEND_VERSION__) {
          socket.close()
          window.location.reload()
          return
        }
        receive(message)
      },
      // 操作ボタンを持たない常設画面なので、切断後も待ち時間を上限30秒で再接続する。
      retryDelay: attempt => Math.min(1000 * 2 ** (attempt - 1), 30_000),
    })
    return () => socket.close()
  }, [receive])

  return <main className="whiteboard-screen"><BoardArea widget={widget} whiteboard={board} theme={theme.mode} /></main>
}
