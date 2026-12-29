import { requestJSON } from '../../shared/backend'

export type GlobalState = {
  key: string
  value: unknown
  updated_at: string
}

export async function listGlobalStates(signal?: AbortSignal): Promise<GlobalState[]> {
  const data = await requestJSON<{ states: GlobalState[] }>('/api/global-states', 'グローバル状態を取得できませんでした', { signal })
  if (!Array.isArray(data?.states)) throw new Error('グローバル状態の形式が不正です')
  return data.states
}
