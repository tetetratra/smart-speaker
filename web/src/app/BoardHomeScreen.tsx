import React from 'react'
import { BoardArea } from '../features/whiteboard/Whiteboard'
import type { WhiteboardState } from '../features/whiteboard/useWhiteboard'
import type { ThemeMode } from '../features/theme/useTheme'
import './BoardHomeScreen.css'

// ホワイトボード/ウィジェットを全面に配置する。操作ボタンは全画面共通。
export function BoardHomeScreen({ whiteboard, widget, theme, onBoardTap }: {
  whiteboard: WhiteboardState; widget: WhiteboardState; theme?: ThemeMode; onBoardTap?: () => void
}) {
  return <main className="board-home-screen" data-app-screen>
    <BoardArea widget={widget} whiteboard={whiteboard} theme={theme} onBoardTap={onBoardTap} />
  </main>
}
