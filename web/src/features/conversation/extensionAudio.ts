// 同一Chromeの既存パネルが、そのオリジンに限って知らせる音声接続の状態。
// このDOMの情報はページ自身の音声接続を止めるためだけに使い、権限や拡張の操作には使わない。
export const extensionPanelID = 'smart-speaker-extension'
export const extensionPanelProtocol = '1'
export const extensionVoiceLeaseMs = 8_000
export const extensionVoiceRefreshMs = 2_500
const waitMs = 5_000

export type AudioSource = 'local' | 'checking' | 'extension' | 'disabled'
// 画面だけを使う場合は、拡張の状態に関係なくこのページの音声接続を作らない。
export function requestedAudioSource(source: AudioSource, enabled: boolean): AudioSource {
  return enabled ? source : 'disabled'
}

export type VoiceAnnouncement = 'ready' | 'pending' | 'unavailable'
type Decision = { source: AudioSource; deadline?: number }

export function readAnnouncement(dataset: DOMStringMap | undefined, now: number, hidden = false): VoiceAnnouncement {
  if (dataset?.speakerProtocol !== extensionPanelProtocol) return 'unavailable'
  if (dataset.speakerSnapshot !== 'done') return 'pending'
  const status = dataset.speakerVoice
  if (status === 'ready' || status === 'pending') {
    const until = Number(dataset.speakerVoiceUntil)
    // 背景タブのタイマー抑制だけでマイクを取り戻さない。明示的な停止通知は通常通り反映し、
    // 表示されたときに期限切れを再判定する。
    if (status === 'ready' && hidden) return 'ready'
    return Number.isFinite(until) && until > now ? status : 'pending'
  }
  return 'unavailable'
}

// 最初の判定だけ待つ。通常音声が始まった後は拡張の接続が成功したときだけ切り替える。
// 復旧を繰り返す拡張の pending 状態で、Web側のマイクの開始/停止を繰り返さない。
export function decideAudioSource(previous: Decision | undefined, status: VoiceAnnouncement, now: number): Decision {
  if (status === 'ready') return { source: 'extension' }
  if (status === 'unavailable' || previous?.source === 'local') return { source: 'local' }
  const deadline = previous?.deadline ?? now + waitMs
  return deadline > now ? { source: 'checking', deadline } : { source: 'local' }
}

export function watchExtensionAudio(onChange: (source: AudioSource) => void): { initial: AudioSource; stop(): void } {
  const root = document.documentElement
  let host = document.getElementById(extensionPanelID)
  let decision = decideAudioSource(undefined, readAnnouncement(host?.dataset, Date.now(), document.hidden), Date.now())
  const initial = decision.source
  let timer: number | undefined
  const hostObserver = new MutationObserver(() => update())
  const rootObserver = new MutationObserver(() => update())
  const observeHost = () => {
    hostObserver.disconnect()
    if (host) hostObserver.observe(host, { attributes: true, attributeFilter: ['data-speaker-protocol', 'data-speaker-snapshot', 'data-speaker-voice', 'data-speaker-voice-until'] })
  }
  function update() {
    window.clearTimeout(timer)
    const nextHost = document.getElementById(extensionPanelID)
    if (nextHost !== host) {
      host = nextHost
      observeHost()
    }
    const now = Date.now()
    const previous = decision.source
    decision = decideAudioSource(decision, readAnnouncement(host?.dataset, now, document.hidden), now)
    if (previous !== decision.source) onChange(decision.source)
    const until = Number(host?.dataset.speakerVoiceUntil)
    const next = [decision.deadline, decision.source === 'extension' && until > now ? until : undefined].filter((time): time is number => time !== undefined)
    if (next.length) timer = window.setTimeout(update, Math.max(1, Math.min(...next) - now))
  }
  observeHost()
  rootObserver.observe(root, { childList: true })
  document.addEventListener('visibilitychange', update)
  update()
  return {
    initial,
    stop() {
      window.clearTimeout(timer)
      hostObserver.disconnect()
      rootObserver.disconnect()
      document.removeEventListener('visibilitychange', update)
    },
  }
}
