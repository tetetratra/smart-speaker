import { settingsMode } from './settingsMode.ts'
import type { SessionState } from './sessionReducer.ts'

export type SpeakerPanelState = {
  text: string
  utterance: string
  mode: ReturnType<typeof settingsMode>
  theme: string
}

// 拡張機能とアプリ画面は同じ吹き出しの内容・受付状態を使う。
export function speakerPanelState(session: SessionState, wake: { required: boolean; awake: boolean } | undefined, theme: string): SpeakerPanelState {
  return { text: session.speech?.text ?? '', utterance: session.utterance?.text ?? '', mode: settingsMode(session, wake), theme }
}

// ページのスタイルから独立した同じパネルを、拡張機能/アプリ画面のどちらにも配置する。
// 呼び出し元がホストの配置・表示期間・ホームボタンの操作を管理する。
export function createSpeakerPanel(themeCSS: string, onHome: () => void) {
  const host = document.createElement('div')
  host.style.cssText = 'all:initial;position:fixed;right:16px;bottom:16px;z-index:2147483647;max-width:calc(100vw - 32px);pointer-events:none'
  const shadow = host.attachShadow({ mode: 'closed', delegatesFocus: true })
  shadow.innerHTML = `<style>
    ${themeCSS.replaceAll(':root[data-theme="dark"]', ':host([data-theme="dark"])').replaceAll(':root', ':host')}
    section{font:14px/1.5 system-ui;color:#222;width:280px;max-width:calc(100vw - 32px);display:flex;flex-direction:column;align-items:flex-end;gap:8px}
    p{box-sizing:border-box;margin:0;padding:10px 14px;max-width:100%;max-height:25vh;overflow:auto;white-space:pre-wrap;background:#fff;border:1px solid #ddd;border-radius:12px;box-shadow:0 2px 10px #0002;pointer-events:auto}
    p:empty{display:none}button{pointer-events:auto;border:1px solid #bbb;border-radius:50%;width:44px;height:44px;font-size:24px;cursor:pointer;color:var(--live-text)}
    button.off{background:var(--live-status-off)}button.inactive{background:var(--live-status-inactive)}button.normal{background:#fff;color:#252525}button.vad-waiting{background:var(--live-panel-soft)}button.awake{background:var(--live-status-awake)}button.dozing{background:var(--live-status-dozing)}
  </style><section aria-label="スマートスピーカー"><p id="utterance"></p><p id="reply" aria-live="polite"></p><button aria-label="アプリ画面を開く" title="アプリ画面を開く" class="off">⌂</button></section>`
  const utterance = shadow.querySelector<HTMLParagraphElement>('#utterance')!
  const reply = shadow.querySelector<HTMLParagraphElement>('#reply')!
  const button = shadow.querySelector<HTMLButtonElement>('button')!
  button.onclick = onHome
  const render = (state?: SpeakerPanelState) => {
    host.dataset.theme = state?.theme === 'dark' ? 'dark' : 'light'
    utterance.textContent = state?.utterance ?? ''
    reply.textContent = state?.text ?? ''
    button.className = state?.mode ?? 'off'
  }
  return { host, render }
}
