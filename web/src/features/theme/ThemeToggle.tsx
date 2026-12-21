import React from 'react'
import type { ThemeState } from './useTheme'
import './ThemeToggle.css'

// ダークにするかを切り替えるトグル。結果はサーバーから全画面に届くので、ここでは送るだけ。
export function ThemeToggle({ state }: { state: ThemeState }) {
  const { mode, canSave, error, save } = state
  const dark = mode === 'dark'
  return (
    <div className="theme-toggle">
      <button
        type="button"
        role="switch"
        aria-label="ダーク"
        aria-checked={dark}
        className="live-control-btn"
        disabled={!canSave}
        onClick={() => save(dark ? 'light' : 'dark')}
      >
        <span className={`live-toggle-switch ${dark ? 'on' : ''}`} aria-hidden="true" />
        ダーク
      </button>
      {error && <span role="alert">{error}</span>}
    </div>
  )
}
