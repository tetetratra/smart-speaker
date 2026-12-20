import type { HistoryEntry } from './history.ts'

export const routingMarks = [
  { key: 'realtime_context', label: '会話AIに渡す', path: 'M4.5 8a5.5 5.5 0 1 1 9.1 4.2c-1.1.9-1.9 1.6-2.2 2.9a2.6 2.6 0 0 1-5.1-.3 M7.2 8a2.8 2.8 0 1 1 5 1.7c-.5.6-1 .9-1.8.9-.8 0-1.1.6-1.1 1.3' },
  { key: 'model_should_respond', label: '頭脳AIに応答を求める', path: 'M5 6.5h10a1.5 1.5 0 0 1 1.5 1.5v6.5A1.5 1.5 0 0 1 15 16H5a1.5 1.5 0 0 1-1.5-1.5V8A1.5 1.5 0 0 1 5 6.5Z M10 6.5v-3 M1.7 10v2.5 M18.3 10v2.5 M7.3 10.3v.6 M12.7 10.3v.6 M7.8 13.4h4.4' },
  { key: 'user_already_knows', label: 'ホワイトボードに出す', path: 'M2 4.5h16v10H2z M6 17h8' },
] as const

export function activeRoutingMarks(entry: Pick<HistoryEntry, 'role' | 'realtime_context' | 'model_should_respond' | 'user_already_knows'>) {
  return routingMarks.filter(mark => {
    // 音声発話は吹き出しだけ。旧記録をライブ画面に表示しても、不明な項目には印を出さない。
    if (mark.key === 'user_already_knows') return entry.user_already_knows === false && entry.role !== 'user'
    return entry[mark.key] === true
  })
}
