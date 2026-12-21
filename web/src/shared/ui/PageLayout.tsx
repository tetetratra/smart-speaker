import React, { createContext, useContext } from 'react'
import type { Screen } from '../../app/routes'
import './PageLayout.css'

export const PageNavigationContext = createContext<(screen: Screen) => void>(() => {})

// メイン画面以外の外枠。本文をスクロールさせ、画面を移動するボタンは上端に表示する。
// 中身の領域は、収まらなければこの枠の中でスクロールする。
export function PageLayout({ onBack, children }: { onBack: () => void; children: React.ReactNode }) {
  const navigate = useContext(PageNavigationContext)
  return (
    <div className="page-layout">
      <nav className="page-layout-navigation" aria-label="各画面への移動">
        <button className="page-layout-back" onClick={onBack}>app画面</button>
        {([['settings', '設定画面'], ['history', '会話履歴'], ['usage', 'AI利用量'], ['scenes', 'リモコン'], ['memory', 'メモリ'], ['actions', 'アクション'], ['schedules', 'スケジュール'], ['shell', 'シェル実行環境']] as const).map(([screen, label]) => (
          <button key={screen} className="page-layout-back" onClick={() => navigate(screen)}>{label}</button>
        ))}
      </nav>
      <div className="page-layout-body">{children}</div>
    </div>
  )
}
