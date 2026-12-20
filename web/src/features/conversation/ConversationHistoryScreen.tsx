import React, { useEffect, useMemo, useRef, useState } from 'react'
import { requestJSON } from '../../shared/backend'
import { PageLayout } from '../../shared/ui/PageLayout'
import { Whiteboard } from '../whiteboard/Whiteboard'
import { RoutingLegend } from '../whiteboard/RoutingMarks'
import { historyEntries } from '../whiteboard/history'
import type { ConversationRecord } from './protocol'
import type { ConnectionStatus } from './sessionReducer'

// 保存済みの履歴はこの画面だけで取得し、吹き出しやツールによる画面移動には使わない。
export function ConversationHistoryScreen({ records, currentConversationStartId, connection, onBack }: {
  records: Map<string, ConversationRecord>
  currentConversationStartId?: string
  connection: ConnectionStatus
  onBack: () => void
}) {
  const [saved, setSaved] = useState<{ records: ConversationRecord[]; startId?: string; baseline: Map<string, ConversationRecord> }>()
  const liveRecords = useRef(records)
  liveRecords.current = records
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    const baseline = liveRecords.current
    setError('')
    requestJSON<{ records: ConversationRecord[]; current_conversation_start_id?: string }>(
      '/api/conversation?since=0001-01-01T00:00:00Z', '会話履歴を取得できませんでした', { signal: controller.signal },
    ).then(data => setSaved({ records: data.records, startId: data.current_conversation_start_id, baseline }))
      .catch(err => { if (!controller.signal.aborted) setError(err instanceof Error ? err.message : '会話履歴を取得できませんでした') })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [connection, currentConversationStartId])
  const { past, current } = useMemo(() => {
    const merged = new Map(saved?.records.map(record => [record.id, record]))
    // 取得開始後の差分だけを重ね、サーバーでメモリ化済みの古い履歴を復活させない。
    for (const record of records.values()) {
      if (saved?.baseline.get(record.id) !== record) merged.set(record.id, record)
    }
    // サーバーが示した先頭で分けたあと、各側を呼び出し時刻で並べる。
    // 後から届いた結果も、表示用の時刻だけで前の会話へ戻さない。
    const start = currentConversationStartId && merged.has(currentConversationStartId)
      ? currentConversationStartId : saved?.startId
    const all = [...merged.values()]
    const boundary = Math.max(0, all.findIndex(record => record.id === start))
    return {
      past: historyEntries(all.slice(0, boundary).filter(record => !record.omit_from_past_history)),
      current: historyEntries(all.slice(boundary)),
    }
  }, [saved, records, currentConversationStartId])
  return (
    <PageLayout onBack={onBack}>
      <h1>会話履歴</h1>
      <RoutingLegend />
      {error && <div role="alert" className="error-banner">{error}</div>}
      {loading ? <p>読み込み中…</p> : <Whiteboard tools={current} pastTools={past} history />}
    </PageLayout>
  )
}
