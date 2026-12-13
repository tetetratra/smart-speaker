import { requestJSON } from '../../shared/backend'

export async function listParticipants(signal?: AbortSignal): Promise<string[]> {
  const data = await requestJSON<{ participants: string[] }>('/api/participants', '会話相手一覧を取得できませんでした', { signal })
  return data.participants
}
