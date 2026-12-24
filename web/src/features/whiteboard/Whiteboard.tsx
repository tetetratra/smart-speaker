import React, { lazy, Suspense, useLayoutEffect, useRef } from 'react'
import type { ThemeMode } from '../theme/useTheme'
import type { WhiteboardState } from './useWhiteboard'
import './Whiteboard.css'

const BlockKitBoard = lazy(() => import('./BlockKitBoard'))

export function Whiteboard({ board, theme }: { board: WhiteboardState; theme?: ThemeMode }) {
  const { blocks, revision } = board
  const frame = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    frame.current?.scrollTo(0, 0)
  }, [revision])
  return <div className="live-board live-block-board" aria-label="ホワイトボード" ref={frame}
    tabIndex={blocks.length > 0 ? 0 : -1} data-remote-scroll>
    {blocks.length > 0 && <Suspense fallback={null}><BlockKitBoard key={revision} blocks={blocks} theme={theme} /></Suspense>}
  </div>
}
