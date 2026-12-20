import type { HistoryEntry } from './history.ts'

export const routingMarks = [
  { key: 'realtime_context', label: '会話AIに渡す', path: 'M4.5 8a5.5 5.5 0 1 1 9.1 4.2c-1.1.9-1.9 1.6-2.2 2.9a2.6 2.6 0 0 1-5.1-.3 M7.2 8a2.8 2.8 0 1 1 5 1.7c-.5.6-1 .9-1.8.9-.8 0-1.1.6-1.1 1.3' },
  { key: 'model_should_respond', label: '頭脳AIに応答を求める', path: 'M5 6.5h10a1.5 1.5 0 0 1 1.5 1.5v6.5A1.5 1.5 0 0 1 15 16H5a1.5 1.5 0 0 1-1.5-1.5V8A1.5 1.5 0 0 1 5 6.5Z M10 6.5v-3 M1.7 10v2.5 M18.3 10v2.5 M7.3 10.3v.6 M12.7 10.3v.6 M7.8 13.4h4.4' },
  { key: 'user_already_knows', label: 'ホワイトボードに出す', path: 'M2 4.5h16v10H2z M6 17h8' },
  { key: 'model_already_knows', label: 'AI受け取り済み', help: 'AIがすでに受け取った内容です。この記録を会話AIに改めて渡しません。', path: 'M5 3.5h10a2.5 2.5 0 0 1 2.5 2.5v5a2.5 2.5 0 0 1-2.5 2.5H8l-4 3v-3.2A2.5 2.5 0 0 1 2.5 11V6A2.5 2.5 0 0 1 5 3.5Z M7 8.5l2 2 4-4' },
  { key: 'subscribable', label: 'スケジュールが購読できる', help: 'スケジュールがこの種類の記録を受け取れます。実行済みという意味ではありません。', path: 'M3.5 5h13A1.5 1.5 0 0 1 18 6.5v7a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 2 13.5v-7A1.5 1.5 0 0 1 3.5 5Z M2.5 6l7.5 5.2L17.5 6' },
] as const

export function activeRoutingMarks(entry: Pick<HistoryEntry, 'role' | (typeof routingMarks)[number]['key']>) {
  return routingMarks.filter(mark => {
    // 音声発話は吹き出しだけ。旧記録をライブ画面に表示しても、不明な項目には印を出さない。
    if (mark.key === 'user_already_knows') return entry.user_already_knows === false && entry.role !== 'user'
    return entry[mark.key] === true
  })
}
