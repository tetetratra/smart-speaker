import React, { lazy, Suspense, useLayoutEffect, useMemo, useRef } from 'react'
import type { ThemeMode } from '../theme/useTheme'
import type { WhiteboardBlocks, WhiteboardState } from './useWhiteboard'
import { groupBoardBlocks } from './boardGroups'
import './Whiteboard.css'

const BlockKitBoard = lazy(() => import('./BlockKitBoard'))
const HtmlBoard = lazy(() => import('./HtmlBoard'))

function BoardContent({ blocks, theme, label, revision }: { blocks: WhiteboardBlocks; theme?: ThemeMode; label: string; revision: number | string }) {
  const groups = useMemo(() => groupBoardBlocks(blocks), [blocks])
  return blocks.length > 0 && <Suspense fallback={null}>{groups.map((group, index) => group.kind === 'html'
    ? <HtmlBoard key={`${revision}:${theme}:${index}`} html={group.html} theme={theme} label={label} />
    : <BlockKitBoard key={`${revision}:${theme}:${index}`} blocks={group.blocks} theme={theme} />)}</Suspense>
}

export function Whiteboard({ board, theme, label }: { board: WhiteboardState; theme?: ThemeMode; label: string }) {
  const { blocks, revision, history } = board
  const frame = useRef<HTMLDivElement>(null)
  const latest = useRef<HTMLElement>(null)
  const previousRevision = useRef<number>()
  const following = useRef(true)
  const historyIds = history?.map(entry => entry.id).join('\0')
  const seekLatest = (behavior: ScrollBehavior) => {
    const element = frame.current
    const page = latest.current
    if (!element || !page) return
    const padding = parseFloat(getComputedStyle(element).paddingTop) || 0
    element.scrollTo({ top: Math.max(0, page.offsetTop - padding), behavior })
  }
  useLayoutEffect(() => {
    const element = frame.current
    if (!element) return
    const resize = () => {
      const style = getComputedStyle(element)
      const height = element.clientHeight - (parseFloat(style.paddingTop) || 0) - (parseFloat(style.paddingBottom) || 0)
      if (height <= 0) return
      element.style.setProperty('--board-page-height', `${height}px`)
      if (following.current && latest.current) seekLatest('auto')
    }
    const observer = new ResizeObserver(resize)
    resize()
    observer.observe(element)
    return () => observer.disconnect()
  }, [])
  useLayoutEffect(() => {
    if (!history) {
      frame.current?.scrollTo(0, 0)
      return
    }
    const previous = previousRevision.current
    previousRevision.current = revision
    const updated = previous !== undefined && previous !== 0 && previous !== revision
    if (updated || following.current) {
      following.current = true
      const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
      seekLatest(updated && !reducedMotion ? 'smooth' : 'auto')
    }
  }, [revision, historyIds])
  const navigatePage = (direction: -1 | 1) => {
    const element = frame.current
    if (!element) return
    const padding = parseFloat(getComputedStyle(element).paddingTop) || 0
    const positions = [...element.querySelectorAll<HTMLElement>('.live-board-page')].map(page => Math.max(0, page.offsetTop - padding))
    const target = direction < 0
      ? positions.filter(position => position < element.scrollTop - 4).at(-1)
      : positions.find(position => position > element.scrollTop + 4)
    if (target !== undefined) element.scrollTo({ top: target, behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
  }
  const content = <div className={`live-board live-block-board${history ? ' live-board-history' : ''}`} aria-label={label} ref={frame}
    tabIndex={blocks.length > 0 || !!history?.length ? 0 : -1} data-remote-scroll
    onScroll={history ? () => {
      const element = frame.current
      const page = latest.current
      if (element && page) following.current = element.scrollTop >= page.offsetTop - (parseFloat(getComputedStyle(element).paddingTop) || 0) - 32
    } : undefined}>
    {history ? <>
      {history.map(entry => <section key={entry.id} className="live-board-page" aria-label="以前のホワイトボード">
        <BoardContent blocks={entry.blocks} theme={theme} label={label} revision={entry.id} />
      </section>)}
      <section ref={latest} className="live-board-page" aria-label="現在のホワイトボード">
        <BoardContent blocks={blocks} theme={theme} label={label} revision={revision} />
      </section>
    </> : <BoardContent blocks={blocks} theme={theme} label={label} revision={revision} />}
  </div>
  // 隔離したHTMLの上から親へタッチ操作を転送できないため、親側の余白と移動ボタンを残す。
  if (!history) return content
  return <div className="board-history-frame">
    {content}
    {!!history.length && <nav className="board-history-navigation" aria-label="ホワイトボード履歴の移動">
      <button type="button" onClick={() => navigatePage(-1)} aria-label="以前のホワイトボードへ" title="以前のホワイトボードへ">↑</button>
      <button type="button" onClick={() => navigatePage(1)} aria-label="新しいホワイトボードへ" title="新しいホワイトボードへ">↓</button>
    </nav>}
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
