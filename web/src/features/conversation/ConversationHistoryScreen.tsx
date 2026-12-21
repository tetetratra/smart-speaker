import React, { useEffect, useMemo, useRef, useState } from 'react'
import { requestJSON } from '../../shared/backend'
import { PageLayout } from '../../shared/ui/PageLayout'
import { Whiteboard } from '../whiteboard/Whiteboard'
import { RoutingLegend } from '../whiteboard/RoutingMarks'
import { historyEntries } from '../whiteboard/history'
import type { ConversationRecord } from './protocol'
import type { ConnectionStatus } from './sessionReducer'

type HistoryCapacity = {
  max_bytes: number
  retain_bytes: number
  enabled: boolean
  last_measurement: { bytes: number; checked_at: string } | null
}
const formatBytes = new Intl.NumberFormat('ja-JP')
const formatCheckedAt = new Intl.DateTimeFormat('ja-JP', { dateStyle: 'short', timeStyle: 'short' })

function PastHistoryCapacity({ capacity }: { capacity: HistoryCapacity }) {
  const last = capacity.last_measurement
  return (
    <section aria-label="過去の会話の容量">
      <div>過去の会話：{last ? `${formatBytes.format(last.bytes)} / ${formatBytes.format(capacity.max_bytes)} バイト` : `未計測（上限 ${formatBytes.format(capacity.max_bytes)} バイト）`}</div>
      <div>{capacity.enabled ? `上限を超えると ${formatBytes.format(capacity.retain_bytes)} バイト以下まで整理` : '自動整理は無効'}</div>
      {last && <div>最終計測：<time dateTime={last.checked_at}>{formatCheckedAt.format(new Date(last.checked_at))}</time></div>}
    </section>
  )
}

// 保存済みの履歴はこの画面だけで取得し、吹き出しやツールによる画面移動には使わない。
export function ConversationHistoryScreen({ records, currentConversationStartId, connection, onBack }: {
  records: Map<string, ConversationRecord>
  currentConversationStartId?: string
  connection: ConnectionStatus
  onBack: () => void
}) {
  const [saved, setSaved] = useState<{ records: ConversationRecord[]; startId?: string; capacity?: HistoryCapacity; baseline: Map<string, ConversationRecord> }>()
  const liveRecords = useRef(records)
  liveRecords.current = records
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    const baseline = liveRecords.current
    setError('')
    requestJSON<{ records: ConversationRecord[]; current_conversation_start_id?: string; history_capacity?: HistoryCapacity }>(
      '/api/conversation?since=0001-01-01T00:00:00Z', '会話履歴を取得できませんでした', { signal: controller.signal },
    ).then(data => setSaved({ records: data.records, startId: data.current_conversation_start_id, capacity: data.history_capacity, baseline }))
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
      {saved?.capacity && <PastHistoryCapacity capacity={saved.capacity} />}
      <RoutingLegend />
      {error && <div role="alert" className="error-banner">{error}</div>}
      {loading ? <p>読み込み中…</p> : <Whiteboard tools={current} pastTools={past} history />}
    </PageLayout>
  )
}
