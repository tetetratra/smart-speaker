import type { Action } from './api.ts'

// サーバーの ResolveAction と同じく、名前が重複している定義は実行候補から除く。
export function executableActions(actions: readonly Action[]): Action[] {
  const counts = new Map<string, number>()
  for (const action of actions) counts.set(action.name, (counts.get(action.name) ?? 0) + 1)
  return actions.filter(action => counts.get(action.name) === 1 && (action.kind === 'custom' || action.ai_callable))
}
