import type { Action } from './api.ts'

export type ActionKindFilter = 'all' | Action['kind']
export type ActionAIFilter = 'all' | 'callable' | 'restricted'
export type ActionFilters = { query: string; kind: ActionKindFilter; tag: string; ai: ActionAIFilter }

export function tagsFromActions(actions: readonly Action[]): string[] {
  return [...new Set(actions.flatMap(action => action.tags ?? []))].sort((a, b) => a.localeCompare(b, 'ja'))
}

export function parseTags(text: string): string[] {
  return [...new Set(text.split('\n').map(tag => tag.trim()).filter(Boolean))]
}

// URLのuiなど、別の機能が持つパラメータは変更しない。
export function filtersFromSearch(search: string): ActionFilters {
  const params = new URLSearchParams(search)
  const kind = params.get('kind')
  const ai = params.get('ai')
  return { query: params.get('q') ?? '', tag: params.get('tag') ?? '',
    kind: kind === 'custom' || kind === 'builtin' ? kind : 'all',
    ai: ai === 'callable' || ai === 'restricted' ? ai : 'all' }
}

export function searchWithFilters(search: string, filters: ActionFilters): string {
  const params = new URLSearchParams(search)
  for (const [key, value] of Object.entries({ q: filters.query, tag: filters.tag, kind: filters.kind === 'all' ? '' : filters.kind, ai: filters.ai === 'all' ? '' : filters.ai })) {
    if (value) params.set(key, value)
    else params.delete(key)
  }
  return params.toString()
}

// 一覧はAPIから取得済みのアクションを絞り込む。実行や登録済みのデータには影響しない。
export function filterActions(actions: readonly Action[], query: string, kind: ActionKindFilter, tag = '', ai: ActionAIFilter = 'all'): Action[] {
  const needle = query.trim().toLocaleLowerCase()
  return actions
    .filter(action => (kind === 'all' || action.kind === kind)
      && (!tag || (action.tags ?? []).includes(tag))
      && (ai === 'all' || (!action.name_conflict && action.ai_callable) === (ai === 'callable'))
      && (!needle || action.name.toLocaleLowerCase().includes(needle) || action.description.toLocaleLowerCase().includes(needle) || (action.short_description ?? '').toLocaleLowerCase().includes(needle)))
    .sort((a, b) => Number(a.kind === 'custom') - Number(b.kind === 'custom') || a.name.localeCompare(b.name, 'ja'))
}
