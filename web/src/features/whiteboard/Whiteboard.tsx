import React, { lazy, Suspense, useLayoutEffect, useMemo, useRef } from 'react'
import type { ThemeMode } from '../theme/useTheme'
import type { WhiteboardBlocks, WhiteboardState } from './useWhiteboard'
import { groupBoardBlocks } from './boardGroups'
import { boardScrollPosition, type BoardScrollState } from './boardScroll'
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
  const content = useRef<HTMLDivElement>(null)
  const latest = useRef<HTMLElement>(null)
  const previousRevision = useRef<number>()
  const scrollState = useRef<BoardScrollState>({ following: true, behavior: 'auto' })
  const historyIds = history?.map(entry => entry.id).join('\0')
  const latestOffset = () => {
    const element = frame.current
    const page = latest.current
    if (!element || !page || element.clientHeight === 0) return undefined
    const padding = parseFloat(getComputedStyle(element).paddingTop) || 0
    return Math.max(0, Math.min(page.offsetTop - padding, element.scrollHeight - element.clientHeight))
  }
  const seekLatest = (behavior: ScrollBehavior) => {
    const element = frame.current
    const top = latestOffset()
    if (!element || top === undefined) return
    const current = scrollState.current
    const moving = current.behavior === 'smooth' && current.target === top
    const reached = Math.abs(element.scrollTop - top) <= 1
    scrollState.current = { following: true, behavior: reached ? 'auto' : behavior, target: top }
    // 同じ目標に移動中ならアニメーションを始め直さない。
    if (!reached && !(moving && behavior === 'smooth')) element.scrollTo({ top, behavior })
  }
  const stopAutomaticScroll = () => {
    const element = frame.current
    if (!element || scrollState.current.behavior !== 'smooth') return
    // 利用者が操作を始めたらアニメーションの途中位置で止める。
    scrollState.current = { following: false, behavior: 'auto' }
    element.scrollTo({ top: element.scrollTop, behavior: 'auto' })
  }
  useLayoutEffect(() => {
    const element = frame.current
    if (!element) return
    const resize = () => {
      const style = getComputedStyle(element)
      const height = element.clientHeight - (parseFloat(style.paddingTop) || 0) - (parseFloat(style.paddingBottom) || 0)
      if (height <= 0) {
        if (scrollState.current.following) scrollState.current = { following: true, behavior: 'auto' }
        return
      }
      element.style.setProperty('--board-page-height', `${height}px`)
      if (scrollState.current.following && latest.current) seekLatest(scrollState.current.behavior)
    }
    const observer = new ResizeObserver(resize)
    resize()
    observer.observe(element)
    // 過去のボードは内容に応じた高さになる。遅延読み込みや画像の描画後も、
    // 最新を見ている間だけ新しい位置に追従する。
    if (content.current) observer.observe(content.current)
    if (latest.current) observer.observe(latest.current)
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
    if (updated) {
      // チャットのボードを折りたたんでいる間の更新も、次回表示時は最新へ移動する。
      scrollState.current = { following: true, behavior: 'auto' }
      const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
      seekLatest(reducedMotion ? 'auto' : 'smooth')
    } else if (scrollState.current.following) {
      seekLatest(scrollState.current.behavior)
    }
  }, [revision, historyIds])
  return <div className={`live-board live-block-board${history ? ' live-board-history' : ''}`} aria-label={label} ref={frame}
    tabIndex={blocks.length > 0 || !!history?.length ? 0 : -1} data-remote-scroll
    onWheel={history ? event => {
      if (event.deltaY !== 0) stopAutomaticScroll()
    } : undefined}
    onPointerDown={history ? event => {
      // ボードをタップするだけでは止めない。スクロールバーを操作する場合だけ停止する。
      const element = event.currentTarget
      if (event.target === element && event.nativeEvent.offsetX >= element.clientLeft + element.clientWidth) stopAutomaticScroll()
    } : undefined}
    onTouchMove={history ? stopAutomaticScroll : undefined}
    onKeyDownCapture={history ? event => {
      if (event.target === event.currentTarget && ['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' '].includes(event.key)) stopAutomaticScroll()
    } : undefined}
    onScroll={history ? () => {
      const element = frame.current
      const top = latestOffset()
      if (element && top !== undefined) scrollState.current = boardScrollPosition(scrollState.current, element.scrollTop, top)
    } : undefined}>
    {history ? <div ref={content}>
      {history.map(entry => <section key={entry.id} className="live-board-page" aria-label="以前のホワイトボード">
        <BoardContent blocks={entry.blocks} theme={theme} label={label} revision={entry.id} />
      </section>)}
      <section ref={latest} className="live-board-page" aria-label="現在のホワイトボード">
        <BoardContent blocks={blocks} theme={theme} label={label} revision={revision} />
      </section>
    </div> : <BoardContent blocks={blocks} theme={theme} label={label} revision={revision} />}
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
