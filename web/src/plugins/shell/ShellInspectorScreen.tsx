import React, { useEffect, useState } from 'react'
import { apiURL, requestJSON } from '../../shared/backend'
import { PageLayout } from '../../shared/ui/PageLayout'
import './ShellInspectorScreen.css'

type Config = { name: string; state: 'ready' | 'missing' | 'unavailable'; content?: string; truncated?: boolean }
type Profile = { state: Config['state']; packages?: string[]; truncated?: boolean }
type Volume = { path: string; state: 'ready' | 'unavailable'; tree?: string; truncated?: boolean }
type Status = { enabled: boolean; configs?: Config[]; profile?: Profile; volumes?: Volume[] }

const failure = 'シェル実行環境の状態を取得できませんでした'

export function ShellInspectorScreen({ onBack }: { onBack: () => void }) {
  const [status, setStatus] = useState<Status | null>(null)
  const [error, setError] = useState('')
  const [watching, setWatching] = useState(false)

  useEffect(() => {
    let closed = false
    let pending: AbortController | undefined
    let queued = false
    const events = new EventSource(apiURL('/api/shell/updates'))
    const refresh = async () => {
      if (closed) return
      if (pending) { queued = true; return }
      const request = new AbortController()
      pending = request
      try {
        const data = await requestJSON<Status>('/api/shell/status', failure, { signal: request.signal })
        if (closed) return
        setStatus(data)
        setError('')
        if (!data.enabled) events.close()
      } catch {
        if (!closed) setError(failure)
      } finally {
        pending = undefined
        if (queued) { queued = false; void refresh() }
      }
    }
    // 接続直後の通知で初回取得する。接続できないときも状態を取り、無効と通信失敗を区別する。
    events.onmessage = () => { setWatching(true); void refresh() }
    events.onerror = () => { setWatching(false); void refresh() }
    return () => {
      closed = true
      events.close()
      pending?.abort()
    }
  }, [])

  return (
    <PageLayout onBack={onBack}>
      <main className="shell-inspector">
        <header className="shell-inspector-heading">
          <h1>シェル実行環境</h1>
          {status?.enabled && (
            <p aria-live="polite">{watching ? '実行完了時に自動更新' : '更新接続を待っています'}</p>
          )}
        </header>
        {error && <p role="alert">{error}{status?.enabled ? '。前回の表示を残しています。' : ''}</p>}
        {!status && !error && <p>状態を読み込み中…</p>}
        {status?.enabled === false && <p>このサーバーではシェル実行環境を有効にしていません。</p>}
        {status?.enabled && (
          <>
            <section className="shell-inspector-section">
              <h2>Nix の設定</h2>
              <p>作業フォルダの対象ファイルをそのまま表示します。認証情報は書かないでください。</p>
              {!status.configs?.some(file => file.state !== 'missing') && (
                <p>未設定。作業フォルダの直下に flake.nix、shell.nix、default.nix はありません。</p>
              )}
              {status.configs?.filter(file => file.state !== 'missing').map(file => (
                <div className="shell-inspector-file" key={file.name}>
                  <h3><code>{file.name}</code></h3>
                  {file.state === 'ready' ? (
                    <>
                      <pre><code>{file.content ?? ''}</code></pre>
                      {file.truncated && <p>先頭16 KiBのみ表示しています。</p>}
                    </>
                  ) : <p>表示できません。通常ファイルではないか、内容を読み取れませんでした。</p>}
                </div>
              ))}
            </section>
            <section className="shell-inspector-section">
              <h2>Nix プロファイル</h2>
              {status.profile?.state === 'ready' ? (
                status.profile.packages?.length ? (
                  <>
                    <pre><code>{status.profile.packages.join('\n')}</code></pre>
                    {status.profile.truncated && <p>一部のパッケージは省略しています。</p>}
                  </>
                ) : <p>有効なパッケージはありません。</p>
              ) : <p>{status.profile?.state === 'missing' ? 'ランナーのプロファイルは未作成です。' : 'ランナーのプロファイルを表示できませんでした。'}</p>}
            </section>
            <section className="shell-inspector-section">
              <h2>永続ボリューム</h2>
              <p>作業フォルダとホームの名前一覧です。隠し項目、認証用フォルダ、リンク先、Nix ストアは表示しません。</p>
              <div className="shell-inspector-volumes">
                {status.volumes?.map(volume => (
                  <div className="shell-inspector-file" key={volume.path}>
                    <h3><code>{volume.path}</code></h3>
                    {volume.state === 'ready' ? (
                      <>
                        <pre><code>{volume.tree ?? ''}</code></pre>
                        {volume.truncated && <p>深さや件数の上限などにより一部を表示していません。</p>}
                      </>
                    ) : <p>読み取れませんでした。</p>}
                  </div>
                ))}
              </div>
            </section>
          </>
        )}
      </main>
    </PageLayout>
  )
}
