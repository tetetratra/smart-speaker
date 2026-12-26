import React, { lazy, Suspense, useLayoutEffect, useMemo, useRef } from 'react'
import type { ThemeMode } from '../theme/useTheme'
import type { WhiteboardState } from './useWhiteboard'
import { groupBoardBlocks } from './boardGroups'
import './Whiteboard.css'

const BlockKitBoard = lazy(() => import('./BlockKitBoard'))
const HtmlBoard = lazy(() => import('./HtmlBoard'))

export function Whiteboard({ board, theme, label }: { board: WhiteboardState; theme?: ThemeMode; label: string }) {
  const { blocks, revision } = board
  const groups = useMemo(() => groupBoardBlocks(blocks), [blocks])
  const frame = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    frame.current?.scrollTo(0, 0)
  }, [revision])
  return <div className="live-board live-block-board" aria-label={label} ref={frame}
    tabIndex={blocks.length > 0 ? 0 : -1} data-remote-scroll>
    {blocks.length > 0 && <Suspense fallback={null}>{groups.map((group, index) => group.kind === 'html'
      ? <HtmlBoard key={`${revision}:${theme}:${index}`} html={group.html} theme={theme} label={label} />
      : <BlockKitBoard key={`${revision}:${theme}:${index}`} blocks={group.blocks} theme={theme} />)}</Suspense>}
  </div>
}

// 2つの独立した表示を同じ描画・スクロール処理に通す。
export function BoardArea({ widget, whiteboard, theme, onBoardTap }: { widget: WhiteboardState; whiteboard: WhiteboardState; theme?: ThemeMode; onBoardTap?: () => void }) {
  // 通常のクリックだけを親へ渡し、リンク・ボタン・テキスト選択等の操作を妨げない。
  const handleClick = (event: React.MouseEvent<HTMLDivElement>) => {
    if (!onBoardTap || event.defaultPrevented || event.button !== 0 || window.getSelection()?.toString()) return
    if (!(event.target instanceof Element) || !event.target.closest('.live-block-board')) return
    if (event.target.closest('a, button, input, textarea, select, summary, [role="button"], [contenteditable]')) return
    onBoardTap()
  }
  return <div className="board-area" onClick={onBoardTap ? handleClick : undefined}>
    <Whiteboard board={widget} theme={theme} label="ウィジェット" />
    <Whiteboard board={whiteboard} theme={theme} label="ホワイトボード" />
  </div>
}
