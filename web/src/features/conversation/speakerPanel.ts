import { settingsMode } from './settingsMode.ts'
import type { SessionState, BubbleEvent } from './sessionReducer.ts'

export type SpeakerPanelState = {
  text: string
  utterance: string
  mode: ReturnType<typeof settingsMode>
  theme: string
  events: Omit<BubbleEvent, 'timestamp'>[]
  expiresAt?: number
}

// 発話・イベントともセッションの一つの期限で消す。
// 拡張へ送るのは見出し・色のみ。本文・画像や非表示の履歴を含めない。
export function speakerPanelState(session: SessionState, wake: { required: boolean; awake: boolean } | undefined, theme: string): SpeakerPanelState {
  return { text: session.speech?.text ?? '', utterance: session.utterance?.text ?? '', mode: settingsMode(session, wake), theme,
    events: session.bubbleEvents.map(({ id, title, tone }) => ({ id, title, tone })), expiresAt: session.bubbleExpiresAt }
}

export const homeIcon = '<path d="M4 10 12 3l8 7v11H4Z"/>'
export const settingsIcon = '<path d="M10.3 2.5h3.4l.6 2.6 1.5.9 2.5-.8 1.7 2.9-1.9 1.8v1.8l1.9 1.9-1.7 2.9-2.5-.8-1.5.9-.6 2.9h-3.4l-.6-2.9-1.5-.9-2.5.8-1.7-2.9 1.9-1.9V9.9L4 8.1l1.7-2.9 2.5.8 1.5-.9Z" transform="translate(0 1)"/><circle cx="12" cy="12" r="3.2"/>'
export const browserIcon = '<circle cx="12" cy="12" r="9"/><ellipse cx="12" cy="12" rx="4" ry="9"/><path d="M3 12h18M5 7h14M5 17h14"/>'

// ページのスタイルから独立した同じパネルを、拡張機能/アプリ画面のどちらにも配置する。
// 呼び出し元がホストの配置・表示期間・ホームボタンの操作を管理する。
export function createSpeakerPanel(themeCSS: string, historyToneCSS: string, onHome: () => void, controls: { onSettings?: () => void; onBrowser?: () => void } = {}) {
  const host = document.createElement('div')
  host.style.cssText = 'all:initial;position:fixed;right:var(--speaker-panel-offset);bottom:var(--speaker-panel-offset);z-index:2147483647;max-width:calc(100vw - var(--speaker-panel-offset) - var(--speaker-panel-offset));pointer-events:none'
  const shadow = host.attachShadow({ mode: 'closed', delegatesFocus: true })
  shadow.innerHTML = `<style>
    ${themeCSS.replaceAll(':root[data-theme="dark"]', ':host([data-theme="dark"])').replaceAll(':root', ':host')}
    section{font:14px/1.5 system-ui;color:#222;width:280px;max-width:calc(100vw - var(--speaker-panel-offset) - var(--speaker-panel-offset));display:flex;flex-direction:column;align-items:flex-end;gap:var(--speaker-panel-gap)}
    .messages{box-sizing:border-box;display:flex;flex-direction:column;align-items:flex-end;gap:8px;width:100%;min-height:0;max-height:max(0px,calc(100dvh - var(--speaker-panel-offset) - var(--speaker-panel-offset) - var(--speaker-control-size) - var(--speaker-panel-gap)));padding:4px;overflow-y:auto;overflow-x:hidden;scrollbar-gutter:stable;overscroll-behavior:contain;pointer-events:auto}
    [hidden]{display:none!important}
    p{flex:none;box-sizing:border-box;margin:0;padding:10px 14px;max-width:100%;max-height:25dvh;overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere;background:#fff;border:1px solid #ddd;border-radius:12px;box-shadow:0 2px 10px #0002;pointer-events:auto}
    p:empty{display:none}
    #utterance{font-size:12px;color:#505050;background:#eeeeee}
    #events{margin:0;padding:0;list-style:none;display:flex;flex-direction:column;align-items:flex-end;gap:6px;width:100%;min-width:0;flex:none}
    #events:empty{display:none}
    #events li{box-sizing:border-box;max-width:100%;min-width:0;padding:3px 8px;border-width:1px;border-style:solid;border-radius:6px;font-size:12px;line-height:1.2;font-weight:700}
    #events li span{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden;text-overflow:ellipsis;overflow-wrap:anywhere;white-space:normal}
    button{pointer-events:auto}
    .speaker-controls{display:flex;align-items:center;gap:var(--speaker-panel-gap)}
    #settings,#browser{background:var(--live-panel)}
    #settings{position:fixed;bottom:var(--speaker-panel-offset);left:var(--speaker-panel-offset)}
    iframe.speaker-fullscreen{position:fixed;inset:0;border:0;width:100vw;height:100vh;height:100dvh;background:var(--live-bg);pointer-events:auto}

    ${historyToneCSS}
    button.off{background:var(--live-status-off)}button.inactive{background:var(--live-status-inactive)}button.normal{background:#fff;color:#252525}button.vad-waiting{background:var(--live-panel-soft)}button.awake{background:var(--live-status-awake)}button.dozing{background:var(--live-status-dozing)}
  </style><section aria-label="スマートスピーカー"><div class="messages" hidden><p id="utterance" aria-label="ユーザーの発話"></p><ol id="events" aria-label="ユーザー向けイベント履歴"></ol><p id="reply" aria-label="AIの発話" aria-live="polite"></p></div><div class="speaker-controls">${controls.onBrowser ? `<button id="browser" class="speaker-round-control" type="button" aria-label="ブラウザ" title="ブラウザ"><svg viewBox="0 0 24 24">${browserIcon}</svg></button>` : ''}<button id="home" type="button" aria-label="ホーム" title="ホーム" class="speaker-round-control off"><svg viewBox="0 0 24 24" aria-hidden="true">${homeIcon}</svg></button></div>${controls.onSettings ? `<button id="settings" type="button" class="speaker-round-control" aria-label="設定" title="設定"><svg viewBox="0 0 24 24">${settingsIcon}</svg></button>` : ''}</section>`
  const utterance = shadow.querySelector<HTMLParagraphElement>('#utterance')!
  const reply = shadow.querySelector<HTMLParagraphElement>('#reply')!
  const events = shadow.querySelector<HTMLOListElement>('#events')!
  const messages = shadow.querySelector<HTMLDivElement>('.messages')!
  const button = shadow.querySelector<HTMLButtonElement>('#home')!
  button.onclick = onHome
  const settings = shadow.querySelector<HTMLButtonElement>('#settings')
  if (settings && controls.onSettings) settings.onclick = controls.onSettings
  const browser = shadow.querySelector<HTMLButtonElement>('#browser')
  if (browser && controls.onBrowser) browser.onclick = controls.onBrowser
  const section = shadow.querySelector('section')!
  // 拡張が描画する全画面表示は、既存の閉じたShadow DOM内で元ページから分離する。
  const showFrame = (frame?: HTMLIFrameElement) => {
    shadow.querySelector('.speaker-fullscreen')?.remove()
    section.hidden = !!frame
    if (frame) { frame.className = 'speaker-fullscreen'; shadow.append(frame) }
  }
  let lastEvents = ""
  let latestState: SpeakerPanelState | undefined
  const render = (state?: SpeakerPanelState) => {
    latestState = state
    const now = Date.now()
    const expired = state?.expiresAt !== undefined && state.expiresAt <= now
    const following = messages.scrollHeight - messages.clientHeight - messages.scrollTop < 8
    host.dataset.theme = state?.theme === 'dark' ? 'dark' : 'light'
    // 同じ文章を再描画して読み上げ通知や本文のスクロール位置をリセットしない。
    if (utterance.textContent !== (expired ? '' : state?.utterance ?? '')) utterance.textContent = expired ? '' : state?.utterance ?? ''
    if (reply.textContent !== (expired ? '' : state?.text ?? '')) reply.textContent = expired ? '' : state?.text ?? ''
    const visibleEvents = expired ? [] : state?.events ?? []
    // 拡張では状態がメッセージごとに複製されるため、内容が同じならDOMも維持する。
    const signature = JSON.stringify(visibleEvents)
    if (lastEvents !== signature) {
      lastEvents = signature
      events.replaceChildren(...visibleEvents.map(event => {
        const item = document.createElement('li')
        item.className = 'live-tool-toast ' + event.tone
        const title = document.createElement('span')
        title.textContent = event.title
        item.title = event.title
        item.append(title)
        return item
      }))
    }
    messages.hidden = !utterance.textContent && !reply.textContent && !visibleEvents.length
    if (following) messages.scrollTop = messages.scrollHeight
    button.className = 'speaker-round-control ' + (state?.mode ?? 'off')
  }
  // 非表示のタブではタイマーが遅れることがあるため、前面復帰時にも絶対期限で確認する。
  const onVisible = () => { if (document.visibilityState === 'visible') render(latestState) }
  document.addEventListener('visibilitychange', onVisible)
  const dispose = () => {
    document.removeEventListener('visibilitychange', onVisible)
    host.remove()
  }
  return { host, render, dispose, showFrame }
}
