import { useEffect, useState } from 'react'
import type { ScreenConnection } from '../../shared/useMessageListeners'

export type WhiteboardBlocks = { type: string; [key: string]: unknown }[]
export type WhiteboardState = { blocks: WhiteboardBlocks; revision: number; history?: import('./boardHistory').BoardHistoryEntry[] }

// 会話履歴の差分とは別に、接続時と変更時に最新のボード全体を受け取る。
export function useWhiteboard(listen: ScreenConnection['listen'], target: 'whiteboard' | 'widget'): WhiteboardState {
  const [board, setBoard] = useState<WhiteboardState>({ blocks: [], revision: 0 })
  useEffect(() => listen(target, message => {
    const { blocks } = message
    if (Array.isArray(blocks)) setBoard(previous => ({ blocks, revision: previous.revision + 1 }))
  }), [listen, target])
  return board
}
