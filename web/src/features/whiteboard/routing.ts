import type { HistoryEntry } from './history.ts'

export const routingMarks = [
  { key: 'realtime_context', label: '判断AIに渡す', path: 'M4.5 8a5.5 5.5 0 1 1 9.1 4.2c-1.1.9-1.9 1.6-2.2 2.9a2.6 2.6 0 0 1-5.1-.3 M7.2 8a2.8 2.8 0 1 1 5 1.7c-.5.6-1 .9-1.8.9-.8 0-1.1.6-1.1 1.3' },
  { key: 'model_should_respond', label: '頭脳AIに応答を求める', path: 'M10 4.4C8.5 2.4 5.5 3 5.6 5.5 3.7 5.5 2.7 7.3 3.4 9 1.7 10.3 2.6 13 4.7 13.5 4.6 16 7.8 17.3 10 15.6 12.2 17.3 15.4 16 15.3 13.5 17.4 13 18.3 10.3 16.6 9 17.3 7.3 16.3 5.5 14.4 5.5 14.5 3 11.5 2.4 10 4.4Z M10 4.4v11.2 M5.6 5.5c0 1.1.6 1.8 1.6 2.2 M3.4 9c1.1-.4 2.3 0 2.8.9 M4.7 13.5c.6-.9 1.4-1.3 2.4-1.3 M14.4 5.5c0 1.1-.6 1.8-1.6 2.2 M16.6 9c-1.1-.4-2.3 0-2.8.9 M15.3 13.5c-.6-.9-1.4-1.3-2.4-1.3' },
  { key: 'user_already_knows', label: 'ユーザーに見せる', path: 'M3.4 12.8 13.2 3a1.2 1.2 0 0 1 1.7 0l2.1 2.1a1.2 1.2 0 0 1 0 1.7l-9.8 9.8-4.6.8z M11.7 4.5l3.8 3.8 M3.4 12.8l3.8 3.8' },
  { key: 'model_already_knows', label: 'AIが生成', help: 'AI側の処理から生まれた記録です。AIの返答や文字起こしのほか、音声セッションの開始なども含みます。', path: 'M5 6.5h10a1.5 1.5 0 0 1 1.5 1.5v6.5A1.5 1.5 0 0 1 15 16H5a1.5 1.5 0 0 1-1.5-1.5V8A1.5 1.5 0 0 1 5 6.5Z M10 6.5v-3 M1.7 10v2.5 M18.3 10v2.5 M7.3 10.3v.6 M12.7 10.3v.6 M7.8 13.4h4.4' },
  { key: 'subscribable', label: 'スケジュールが購読できる', help: 'スケジュールがこの種類の記録を受け取れます。実行済みという意味ではありません。', path: 'M3.5 5h13A1.5 1.5 0 0 1 18 6.5v7a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 2 13.5v-7A1.5 1.5 0 0 1 3.5 5Z M2.5 6l7.5 5.2L17.5 6' },
  { key: 'retain_title_only', label: '過去の会話ではAIに詳細を渡さない', help: '原本は履歴に保存したまま、過去の会話かつ6時間以上経過すると、AIには見出し（画像の場合は画像IDも）だけを渡します。', path: 'M3.5 5.5h13 M7 5.5V3.7h6v1.8 M5 5.5v10.8h10V5.5 M8.5 8.5v4.8 M11.5 8.5v4.8' },
] as const

// 音声発話は吹き出しだけ。旧記録など、表示指定が不明な項目は対象にしない。
export function shouldShowToUser(entry: Pick<HistoryEntry, 'role' | 'user_already_knows'>) {
  return entry.user_already_knows === false && entry.role !== 'user'
}

export function activeRoutingMarks(entry: Pick<HistoryEntry, 'role' | (typeof routingMarks)[number]['key']>) {
  return routingMarks.filter(mark => {
    if (mark.key === 'user_already_knows') return shouldShowToUser(entry)
    return entry[mark.key] === true
  })
}
