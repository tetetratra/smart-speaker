import React, { createContext, useContext, useLayoutEffect, useRef } from 'react'
import type { Screen } from '../../app/routes'
import './PageLayout.css'

type PageNavigation = { navigate: (screen: Screen) => void; menuScrollLeft: React.MutableRefObject<number> }
export const PageNavigationContext = createContext<PageNavigation>({ navigate: () => {}, menuScrollLeft: { current: 0 } })

// メイン画面以外の外枠。本文をスクロールさせ、画面を移動するボタンは上端に表示する。
// 中身の領域は、収まらなければこの枠の中でスクロールする。
export function PageLayout({ onBack, children }: { onBack: () => void; children: React.ReactNode }) {
  const { navigate, menuScrollLeft } = useContext(PageNavigationContext)
  const menu = useRef<HTMLElement>(null)
  // 画面や詳細・一覧の切り替えで外枠が再生成されても、共通のメニューの位置を引き継ぐ。
  useLayoutEffect(() => {
    if (menu.current) menu.current.scrollLeft = menuScrollLeft.current
  }, [menuScrollLeft])
  const go = (move: () => void) => {
    if (menu.current) menuScrollLeft.current = menu.current.scrollLeft
    move()
  }
  return (
    <div className="page-layout">
      <nav ref={menu} className="page-layout-navigation" aria-label="各画面への移動" onScroll={event => { menuScrollLeft.current = event.currentTarget.scrollLeft }}>
        <button className="page-layout-back" onClick={() => go(() => navigate('settings'))}>設定画面</button>
        <button className="page-layout-back" onClick={() => go(onBack)}>アプリ画面</button>
        {([['chat', 'チャット画面'], ['history', '会話履歴'], ['usage', 'AI利用量'], ['memory', 'メモリ'], ['globalstate', 'グローバル状態'], ['actions', 'アクション'], ['schedules', 'スケジュール'], ['shell', 'シェル実行環境']] as const).map(([screen, label]) => (
          <button key={screen} className="page-layout-back" onClick={() => go(() => navigate(screen))}>{label}</button>
        ))}
      </nav>
      <div className="page-layout-body" aria-label="画面の内容" tabIndex={0} data-remote-scroll>{children}</div>
    </div>
  )
}
