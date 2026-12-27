import React, { useMemo } from 'react'
import { PageLayout } from '../../shared/ui/PageLayout'
import { ConversationHistoryList } from '../whiteboard/ConversationHistoryList'
import { RoutingLegend } from '../whiteboard/RoutingMarks'
import { historyEntries } from '../whiteboard/history'
import type { ActiveConversation, HistoryCapacity } from './useActiveConversation'

const formatBytes = new Intl.NumberFormat('ja-JP')
const formatCheckedAt = new Intl.DateTimeFormat('ja-JP', { dateStyle: 'short', timeStyle: 'short' })

function PastHistoryCapacity({ capacity }: { capacity: HistoryCapacity }) {
  const last = capacity.last_measurement
  return (
    <section aria-label="AIに渡す過去の会話の容量">
      <div>AIに渡す過去の会話：{last ? `${formatBytes.format(last.bytes)} / ${formatBytes.format(capacity.max_bytes)} バイト` : `未計測（上限 ${formatBytes.format(capacity.max_bytes)} バイト）`}</div>
      <div>{capacity.enabled ? `上限を超えると ${formatBytes.format(capacity.retain_bytes)} バイト以下まで整理` : '自動整理は無効'}</div>
      {last && <div>最終計測：<time dateTime={last.checked_at}>{formatCheckedAt.format(new Date(last.checked_at))}</time></div>}
    </section>
  )
}

export function ConversationHistoryScreen({ history, onBack }: { history: ActiveConversation; onBack: () => void }) {
  const { records, startId, capacity, loading, error } = history
  const { past, current } = useMemo(() => {
    // サーバーが示した先頭で分けたあと、それぞれを記録時刻順に並べる。
    const all = [...records.values()]
    const boundary = Math.max(0, all.findIndex(record => record.id === startId))
    return {
      past: historyEntries(all.slice(0, boundary)),
      current: historyEntries(all.slice(boundary)),
    }
  }, [records, startId])
  return (
    <PageLayout onBack={onBack}>
      <h1>会話履歴</h1>
      {capacity && <PastHistoryCapacity capacity={capacity} />}
      <RoutingLegend />
      {error && <div role="alert" className="error-banner">{error}</div>}
      {loading ? <p>読み込み中…</p> : <ConversationHistoryList tools={current} pastTools={past} />}
    </PageLayout>
  )
}
