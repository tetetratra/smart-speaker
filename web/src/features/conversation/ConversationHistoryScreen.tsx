import React, { useEffect, useMemo, useRef, useState } from 'react'
import { requestJSON } from '../../shared/backend'
import { PageLayout } from '../../shared/ui/PageLayout'
import { Whiteboard } from '../whiteboard/Whiteboard'
import { RoutingLegend } from '../whiteboard/RoutingMarks'
import { historyEntries } from '../whiteboard/history'
import type { ConversationRecord } from './protocol'
import type { ConnectionStatus } from './sessionReducer'

// 保存済みの履歴はこの画面だけで取得し、吹き出しやツールによる画面移動には使わない。
export function ConversationHistoryScreen({ records, connection, onBack }: {
  records: Map<string, ConversationRecord>
  connection: ConnectionStatus
  onBack: () => void
}) {
  const [saved, setSaved] = useState<{ records: ConversationRecord[]; baseline: Map<string, ConversationRecord> }>()
  const liveRecords = useRef(records)
  liveRecords.current = records
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    const baseline = liveRecords.current
    setError('')
    requestJSON<{ records: ConversationRecord[] }>(
      '/api/conversation?since=0001-01-01T00:00:00Z', '会話履歴を取得できませんでした', { signal: controller.signal },
    ).then(data => setSaved({ records: data.records, baseline }))
      .catch(err => { if (!controller.signal.aborted) setError(err instanceof Error ? err.message : '会話履歴を取得できませんでした') })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [connection])
  const entries = useMemo(() => {
    const merged = new Map(saved?.records.map(record => [record.id, record]))
    // 取得開始後の差分だけを重ね、サーバーでメモリ化済みの古い履歴を復活させない。
    for (const record of records.values()) {
      if (saved?.baseline.get(record.id) !== record) merged.set(record.id, record)
    }
    return historyEntries(merged.values())
  }, [saved, records])
  return (
    <PageLayout onBack={onBack}>
      <h1>会話履歴</h1>
      <RoutingLegend />
      {error && <div role="alert" className="error-banner">{error}</div>}
      {loading ? <p>読み込み中…</p> : <Whiteboard tools={entries} history />}
    </PageLayout>
  )
}
