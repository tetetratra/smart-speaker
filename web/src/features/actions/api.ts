import { requestJSON } from '../../shared/backend'

export type ActionSpec = { name: string; description: string; short_description: string; tags: string[]; parameters: Record<string, unknown>; script: string; ai_callable: boolean }
export type Action = ActionSpec & { id: string; kind: 'builtin' | 'custom'; name_conflict?: boolean }
export function listActions(signal?: AbortSignal): Promise<{ actions: Action[] }> {
  return requestJSON('/api/actions', 'アクションを取得できませんでした', { signal })
}
export async function saveAction(spec: ActionSpec, id?: string): Promise<void> {
  await requestJSON(id ? `/api/actions/${encodeURIComponent(id)}` : '/api/actions', 'アクションを保存できませんでした', { method: id ? 'PUT' : 'POST', body: spec })
}
export async function deleteAction(id: string): Promise<void> {
  await requestJSON(`/api/actions/${encodeURIComponent(id)}`, 'アクションを削除できませんでした', { method: 'DELETE' })
}

export function executeAction(id: string, args: Record<string, unknown>): Promise<{ result: Record<string, unknown> }> {
  return requestJSON(`/api/actions/${encodeURIComponent(id)}/execute`, 'アクションを実行できませんでした', { method: 'POST', body: args })
}
