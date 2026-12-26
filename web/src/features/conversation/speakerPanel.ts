import { settingsMode } from './settingsMode.ts'
import type { SessionState } from './sessionReducer.ts'
import { userHistoryEntries } from '../whiteboard/userHistory.ts'
import { conversationEvents, entryTone, type EntryTone } from '../whiteboard/history.ts'

export type SpeakerPanelEvent = { id: string; title: string; tone: EntryTone; expiresAt: number }
export type SpeakerPanelState = {
  text: string
  utterance: string
  mode: ReturnType<typeof settingsMode>
  theme: string
  events: SpeakerPanelEvent[]
}

// 会話の記録は不変のMapに置き換えられる。発話状態の更新ごとに全履歴を再選別しない。
const eventsCache = new WeakMap<SessionState['records'], SpeakerPanelEvent[]>()
const maxEvents = 3
export const panelEventLifetimeMs = 10_000

// 受信時刻ではなく記録の作成時刻から期限を計算する。再接続や重複受信でも期限を延ばさない。
export function visiblePanelEvents(events: SpeakerPanelEvent[], now: number): SpeakerPanelEvent[] {
  return events.filter(event => Number.isFinite(event.expiresAt) && event.expiresAt > now
    && event.expiresAt <= now + panelEventLifetimeMs + 1000)
}

export function panelEvents(records: SessionState['records'], now = Date.now()): SpeakerPanelEvent[] {
  let events = eventsCache.get(records)
  if (!events) {
    // 旧画面と同じ「ユーザーに見せる」指定だけを使う。発話は専用の吹き出しに任せる。
    const entries = userHistoryEntries(records.values()).filter(entry =>
      entry.role !== 'agent' && entry.role !== 'agent_reply' && !!entry.title?.trim())
    events = conversationEvents(entries).filter(event => Number.isFinite(event.timestamp)).slice(-maxEvents).map(({ id, entry, timestamp }) => ({
      id, title: entry.title!, tone: entryTone(entry), expiresAt: timestamp + panelEventLifetimeMs,
    }))
    eventsCache.set(records, events)
  }
  return visiblePanelEvents(events, now)
}

// 拡張機能とアプリ画面は同じ吹き出しの内容・受付状態・ユーザー向けイベントを使う。
// 拡張へ送るイベントは見出し・色・表示期限だけで、本文・添付画像や非表示の履歴を含めない。
export function speakerPanelState(session: SessionState, wake: { required: boolean; awake: boolean } | undefined, theme: string, now = Date.now()): SpeakerPanelState {
  return { text: session.speech?.text ?? '', utterance: session.utterance?.text ?? '', mode: settingsMode(session, wake), theme, events: panelEvents(session.records, now) }
}

// ページのスタイルから独立した同じパネルを、拡張機能/アプリ画面のどちらにも配置する。
// 呼び出し元がホストの配置・表示期間・ホームボタンの操作を管理する。
export function createSpeakerPanel(themeCSS: string, historyToneCSS: string, onHome: () => void) {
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
    #events{margin:0;padding:0;list-style:none;display:flex;flex-direction:column;align-items:stretch;gap:6px;width:100%;min-width:0;flex:none}
    #events:empty{display:none}
    #events li{box-sizing:border-box;width:100%;min-width:0;padding:3px 8px;border-width:1px;border-style:solid;border-radius:6px;font-size:12px;line-height:1.2;font-weight:700}
    #events li span{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden;text-overflow:ellipsis;overflow-wrap:anywhere;white-space:normal}
    button{pointer-events:auto}
    ${historyToneCSS}
    button.off{background:var(--live-status-off)}button.inactive{background:var(--live-status-inactive)}button.normal{background:#fff;color:#252525}button.vad-waiting{background:var(--live-panel-soft)}button.awake{background:var(--live-status-awake)}button.dozing{background:var(--live-status-dozing)}
  </style><section aria-label="スマートスピーカー"><div class="messages" hidden><p id="utterance" aria-label="ユーザーの発話"></p><ol id="events" aria-label="ユーザー向けイベント履歴"></ol><p id="reply" aria-label="AIの発話" aria-live="polite"></p></div><button type="button" aria-label="アプリ画面を開く" title="アプリ画面を開く" class="speaker-round-control off"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 10 12 3l8 7v11H4Z"/></svg></button></section>`
  const utterance = shadow.querySelector<HTMLParagraphElement>('#utterance')!
  const reply = shadow.querySelector<HTMLParagraphElement>('#reply')!
  const events = shadow.querySelector<HTMLOListElement>('#events')!
  const messages = shadow.querySelector<HTMLDivElement>('.messages')!
  const button = shadow.querySelector<HTMLButtonElement>('button')!
  button.onclick = onHome
  let lastEvents = ""
  let latestState: SpeakerPanelState | undefined
  let timer: ReturnType<typeof setTimeout> | undefined
  const render = (state?: SpeakerPanelState) => {
    latestState = state
    clearTimeout(timer)
    const now = Date.now()
    const following = messages.scrollHeight - messages.clientHeight - messages.scrollTop < 8
    host.dataset.theme = state?.theme === 'dark' ? 'dark' : 'light'
    // 同じ文章を再描画して読み上げ通知や本文のスクロール位置をリセットしない。
    if (utterance.textContent !== (state?.utterance ?? '')) utterance.textContent = state?.utterance ?? ''
    if (reply.textContent !== (state?.text ?? '')) reply.textContent = state?.text ?? ''
    const visibleEvents = visiblePanelEvents(state?.events ?? [], now)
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
    if (visibleEvents.length) {
      const deadline = Math.min(...visibleEvents.map(event => event.expiresAt))
      timer = setTimeout(() => render(latestState), Math.max(1, deadline - now))
    }
  }
  // 非表示のタブではタイマーが遅れることがあるため、前面復帰時にも絶対期限で確認する。
  const onVisible = () => { if (document.visibilityState === 'visible') render(latestState) }
  document.addEventListener('visibilitychange', onVisible)
  const dispose = () => {
    clearTimeout(timer)
    document.removeEventListener('visibilitychange', onVisible)
    host.remove()
  }
  return { host, render, dispose }
}
