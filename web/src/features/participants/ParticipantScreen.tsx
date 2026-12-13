import React, { useEffect, useState } from 'react'
import { PageLayout } from '../../shared/ui/PageLayout'
import { listParticipants } from './api'

// 会話相手はHTTPで名乗ったときに登録される。一覧は画面を開くたびに取得する。
export function ParticipantScreen({ onBack }: { onBack: () => void }) {
  const [names, setNames] = useState<string[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  useEffect(() => {
    const controller = new AbortController()
    listParticipants(controller.signal)
      .then(setNames)
      .catch((err: unknown) => {
        if (!controller.signal.aborted) setError(err instanceof Error ? err.message : '会話相手一覧を取得できませんでした')
      })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [])
  return (
    <PageLayout onBack={onBack}>
      {error && <div className="error-banner">{error}</div>}
      <section className="panel">
        <h1>会話相手一覧</h1>
        {loading ? <p>読み込み中…</p> : names.length ? (
          <ul>{names.map(name => <li key={name}>{name}</li>)}</ul>
        ) : <p>登録された会話相手はいません。</p>}
      </section>
    </PageLayout>
  )
}
