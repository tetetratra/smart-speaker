import React, { useEffect, useState } from 'react'
import { PageLayout } from '../../shared/ui/PageLayout'
import { listGlobalStates, type GlobalState } from './api'
import './GlobalStateScreen.css'

export function GlobalStateScreen({ onBack }: { onBack: () => void }) {
  const [states, setStates] = useState<GlobalState[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [revision, setRevision] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError('')
    listGlobalStates(controller.signal)
      .then(result => { if (!controller.signal.aborted) setStates(result) })
      .catch(err => { if (!controller.signal.aborted) setError(err instanceof Error ? err.message : 'グローバル状態を取得できませんでした') })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [revision])
  return (
    <PageLayout onBack={onBack}>
      {error && <div role="alert" className="error-banner">{error}</div>}
      <section className="panel globalstate-panel">
        <header className="globalstate-header">
          <h1>グローバル状態</h1>
          <button type="button" className="page-layout-back" disabled={loading} onClick={() => setRevision(value => value + 1)}>更新</button>
        </header>
        {loading && <p>読み込み中…</p>}
        {!loading && !error && states.length === 0 && <p>保存済みの状態はありません。</p>}
        <div className="globalstate-list">
          {states.map(state => (
            <article className="globalstate-item" key={state.key}>
              <div className="globalstate-key">{state.key}</div>
              <pre className="globalstate-value">{JSON.stringify(state.value, null, 2)}</pre>
              <time className="globalstate-date" dateTime={state.updated_at}>{new Date(state.updated_at).toLocaleString('ja-JP')}</time>
            </article>
          ))}
        </div>
      </section>
    </PageLayout>
  )
}
