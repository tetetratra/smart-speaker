import { settingsMode } from './settingsMode.ts'
import type { SessionState } from './sessionReducer.ts'
import { userHistoryEntries } from '../whiteboard/userHistory.ts'
import { conversationEvents, entryTone, type EntryTone } from '../whiteboard/history.ts'

export type SpeakerPanelEvent = { id: string; title: string; tone: EntryTone }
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

export function panelEvents(records: SessionState['records']): SpeakerPanelEvent[] {
  const cached = eventsCache.get(records)
  if (cached) return cached
  // 旧画面と同じ「ユーザーに見せる」指定だけを使う。発話は専用の吹き出しに任せる。
  const entries = userHistoryEntries(records.values()).filter(entry =>
    entry.role !== 'agent' && entry.role !== 'agent_reply' && !!entry.title?.trim())
  const events = conversationEvents(entries).slice(-maxEvents).map(({ id, entry }) => ({
    id, title: entry.title!, tone: entryTone(entry),
  }))
  eventsCache.set(records, events)
  return events
}

// 拡張機能とアプリ画面は同じ吹き出しの内容・受付状態・ユーザー向けイベントを使う。
// 拡張へ送るイベントは見出しと色だけで、本文・添付画像や非表示の履歴を含めない。
export function speakerPanelState(session: SessionState, wake: { required: boolean; awake: boolean } | undefined, theme: string): SpeakerPanelState {
  return { text: session.speech?.text ?? '', utterance: session.utterance?.text ?? '', mode: settingsMode(session, wake), theme, events: panelEvents(session.records) }
}

// ページのスタイルから独立した同じパネルを、拡張機能/アプリ画面のどちらにも配置する。
// 呼び出し元がホストの配置・表示期間・ホームボタンの操作を管理する。
export function createSpeakerPanel(themeCSS: string, historyToneCSS: string, onHome: () => void) {
  const host = document.createElement('div')
  host.style.cssText = 'all:initial;position:fixed;right:16px;bottom:16px;z-index:2147483647;max-width:calc(100vw - 32px);pointer-events:none'
  const shadow = host.attachShadow({ mode: 'closed', delegatesFocus: true })
  shadow.innerHTML = `<style>
    ${themeCSS.replaceAll(':root[data-theme="dark"]', ':host([data-theme="dark"])').replaceAll(':root', ':host')}
    section{font:14px/1.5 system-ui;color:#222;width:280px;max-width:calc(100vw - 32px);display:flex;flex-direction:column;align-items:flex-end;gap:8px}
    .messages{display:flex;flex-direction:column;align-items:flex-end;gap:8px;max-width:100%;max-height:min(40dvh,360px);overflow:auto;overscroll-behavior:contain;pointer-events:auto}
    [hidden]{display:none!important}
    p{flex:none;box-sizing:border-box;margin:0;padding:10px 14px;max-width:100%;max-height:25vh;overflow:auto;white-space:pre-wrap;background:#fff;border:1px solid #ddd;border-radius:12px;box-shadow:0 2px 10px #0002;pointer-events:auto}
    p:empty{display:none}
    #utterance{font-size:12px;color:#505050;background:#eeeeee}
    #events{margin:0;padding:0;list-style:none;display:flex;flex-direction:column;align-items:flex-end;gap:6px;max-width:100%;flex:none}
    #events:empty{display:none}
    #events li{box-sizing:border-box;max-width:100%;padding:3px 8px;border-width:1px;border-style:solid;border-radius:6px;font-size:12px;line-height:1.2;font-weight:700}
    #events li span{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden;text-overflow:ellipsis;overflow-wrap:anywhere;white-space:normal}
    button{pointer-events:auto;border:1px solid #bbb;border-radius:50%;width:44px;height:44px;font-size:24px;cursor:pointer;color:var(--live-text)}
    ${historyToneCSS}
    button.off{background:var(--live-status-off)}button.inactive{background:var(--live-status-inactive)}button.normal{background:#fff;color:#252525}button.vad-waiting{background:var(--live-panel-soft)}button.awake{background:var(--live-status-awake)}button.dozing{background:var(--live-status-dozing)}
  </style><section aria-label="スマートスピーカー"><div class="messages" hidden><p id="utterance" aria-label="ユーザーの発話"></p><ol id="events" aria-label="ユーザー向けイベント履歴"></ol><p id="reply" aria-label="AIの発話" aria-live="polite"></p></div><button aria-label="アプリ画面を開く" title="アプリ画面を開く" class="off">⌂</button></section>`
  const utterance = shadow.querySelector<HTMLParagraphElement>('#utterance')!
  const reply = shadow.querySelector<HTMLParagraphElement>('#reply')!
  const events = shadow.querySelector<HTMLOListElement>('#events')!
  const messages = shadow.querySelector<HTMLDivElement>('.messages')!
  const button = shadow.querySelector<HTMLButtonElement>('button')!
  button.onclick = onHome
  let lastEvents = ""
  const render = (state?: SpeakerPanelState) => {
    const following = messages.scrollHeight - messages.clientHeight - messages.scrollTop < 8
    host.dataset.theme = state?.theme === 'dark' ? 'dark' : 'light'
    // 同じ文章を再描画して読み上げ通知や本文のスクロール位置をリセットしない。
    if (utterance.textContent !== (state?.utterance ?? '')) utterance.textContent = state?.utterance ?? ''
    if (reply.textContent !== (state?.text ?? '')) reply.textContent = state?.text ?? ''
    const visibleEvents = state?.events ?? []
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
    button.className = state?.mode ?? 'off'
  }
  return { host, render }
}
