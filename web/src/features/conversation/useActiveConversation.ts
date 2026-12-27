import { useEffect, useMemo, useRef, useState } from 'react'
import { requestJSON } from '../../shared/backend.ts'
import type { ConversationRecord } from './protocol'
import type { ConnectionStatus } from './sessionReducer'

export type HistoryCapacity = {
  max_bytes: number
  retain_bytes: number
  enabled: boolean
  last_measurement: { bytes: number; checked_at: string } | null
}
type Snapshot = { records: ConversationRecord[]; current_conversation_start_id?: string; history_capacity?: HistoryCapacity }
type Saved = Snapshot & { baseline: Map<string, ConversationRecord> }

// 取得開始後に届いた差分だけを重ね、退避済みの古い履歴を復活させない。
export function activeRecords(saved: Saved | undefined, records: Map<string, ConversationRecord>) {
  const merged = new Map(saved?.records.map(record => [record.id, record]))
  for (const record of records.values()) {
    if (saved?.baseline.get(record.id) !== record) merged.set(record.id, record)
  }
  return merged
}

// 会話履歴画面とボード履歴は同じ未退避の履歴を参照する。
export function useActiveConversation(records: Map<string, ConversationRecord>, currentConversationStartId: string | undefined, connection: ConnectionStatus) {
  const [saved, setSaved] = useState<Saved>()
  const live = useRef(records)
  live.current = records
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const lastNotice = useMemo(() => [...records.values()].filter(record => record.source === 'memorize' && !record.error).at(-1)?.id, [records])
  useEffect(() => {
    const controller = new AbortController()
    const baseline = live.current
    setError('')
    requestJSON<Snapshot>(
      '/api/conversation?since=0001-01-01T00:00:00Z', '会話履歴を取得できませんでした', { signal: controller.signal },
    ).then(data => { if (!controller.signal.aborted) setSaved({ ...data, baseline }) })
      .catch(err => { if (!controller.signal.aborted) setError(err instanceof Error ? err.message : '会話履歴を取得できませんでした') })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [connection, currentConversationStartId, lastNotice])
  const merged = useMemo(() => activeRecords(saved, records), [saved, records])
  const startId = currentConversationStartId && merged.has(currentConversationStartId)
    ? currentConversationStartId : saved?.current_conversation_start_id
  return { records: merged, startId, capacity: saved?.history_capacity, loading, error }
}
export type ActiveConversation = ReturnType<typeof useActiveConversation>
