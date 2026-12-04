import React from 'react'
import { ChatScreen } from '../features/chat/ChatScreen'
import { useTheme } from '../features/theme/useTheme'

// ChatApp は、チャット画面（?ui=chat）だけを開くときの App。画面の色はメイン画面と同じくサーバーの設定に従う。
export function ChatApp() {
  useTheme()
  return <ChatScreen />
}
