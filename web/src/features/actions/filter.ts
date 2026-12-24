import type { Action } from './api.ts'

export type ActionKindFilter = 'all' | Action['kind']

// 一覧はAPIから取得済みのアクションを絞り込む。実行や登録済みのデータには影響しない。
export function filterActions(actions: readonly Action[], query: string, kind: ActionKindFilter): Action[] {
  const needle = query.trim().toLocaleLowerCase()
  return actions
    .filter(action => (kind === 'all' || action.kind === kind)
      && (!needle || action.name.toLocaleLowerCase().includes(needle) || action.description.toLocaleLowerCase().includes(needle) || (action.short_description ?? '').toLocaleLowerCase().includes(needle)))
    .sort((a, b) => Number(a.kind === 'custom') - Number(b.kind === 'custom') || a.name.localeCompare(b.name, 'ja'))
}
