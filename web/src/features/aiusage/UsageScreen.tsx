import React, { useCallback, useEffect, useState } from 'react'
import { PageLayout } from '../../shared/ui/PageLayout'
import { requestJSON } from '../../shared/backend'
import { DISPLAY_JPY_PER_USD, aiNames, classNames, formatCost, formatDuration, formatUsagePeriod, purposeNames, sourceNames, statusNames, usageModelLabels, activeUsageGroups, usageMetricCells } from './model'
import type { Call, Report, Stats, UsageRow } from './model'
import './usage.css'

const callStamp = new Intl.DateTimeFormat('ja-JP', {hour: '2-digit', minute: '2-digit', second: '2-digit'})
const conversationHeaders = ['開始・終了', '会話の推定USD', '音声', '文字', '画像', 'AI返答', '追い発話']
const featureHeaders = ['AI', 'モデルID（推論強度）', 'API回数', '課金音声時間', '入力', 'キャッシュ入力', '率', '出力', '通常', 'ツール', '混在・不明', '推定USD']

function CostDisplay({value, unknown = 0}: {value?: number, unknown?: number}) {
  const cost = formatCost(value, unknown)
  return <>{cost.usd}{cost.yen && <span className="usage-cost-yen"> {cost.yen}</span>}</>
}

function FeatureCells({ai, stats}: {ai: string, stats: Stats}) {
  return <>
    <td className={`usage-feature usage-feature-${ai}`}>{aiNames[ai] ?? ai}</td>
    <td className="usage-models">{usageModelLabels(stats).map(label => <div key={label}>{label}</div>)}</td>
    <td>{stats.calls}</td>
    {usageMetricCells(ai, stats).map((value, i) => <td key={i}>{value}</td>)}
    <td><CostDisplay value={stats.cost} unknown={stats.unknown_cost} /></td>
  </>
}

function CallUsage({ call }: {call: Call}) {
  const u = call.usage
  if (call.ai === "transcription") return <span>課金音声時間 {typeof u?.duration_seconds === "number" ? formatDuration({seconds: u.duration_seconds, unknown: 0}) : "不明"}</span>
  const input = u?.input_token_details ?? u?.input_tokens_details
  const activeStats = [
    ['音声 入力', input?.audio_tokens], ['文字 入力', input?.text_tokens], ['画像 入力', input?.image_tokens],
    ['音声 出力', u?.output_token_details?.audio_tokens], ['文字 出力', u?.output_token_details?.text_tokens],
    ['キャッシュ音声', input?.cached_tokens_details?.audio_tokens], ['キャッシュ文字', input?.cached_tokens_details?.text_tokens],
    ['キャッシュ画像', input?.cached_tokens_details?.image_tokens], ['キャッシュ書き込み', input?.cache_write_tokens],
    ['書き込み30分', input?.cache_write_tokens_details?.ttl_30m_tokens], ['書き込み12時間', input?.cache_write_tokens_details?.ttl_12h_tokens],
    ['推論（出力内数）', u?.output_tokens_details?.reasoning_tokens],
  ].filter(([, n]) => typeof n === 'number')
  return <>
    <span>入力 {u?.input_tokens?.toLocaleString() ?? '不明'} ／ 出力 {u?.output_tokens?.toLocaleString() ?? '不明'}</span>
    <span className="usage-muted">キャッシュ {input?.cached_tokens?.toLocaleString() ?? '不明'}</span>
    {activeStats.length > 0 && <details><summary>内訳</summary>{activeStats.map(([name, n]) => <div key={name}>{name}：{n?.toLocaleString()}</div>)}</details>}
  </>
}

function UsageDetails({ row, partial, onClose }: {row: UsageRow, partial: boolean, onClose: () => void}) {
  const period = formatUsagePeriod(row, partial)
  const brain = row.calls?.filter(call => call.ai === 'brain') ?? []
  const requests = new Set(brain.map(call => call.id.slice(0, call.id.lastIndexOf('/'))))
  return <section className="usage-details" aria-label="呼び出しの詳細">
    <header><h2>{period.start} の詳細</h2><button onClick={onClose}>閉じる</button></header>
    <p className="usage-muted">頭脳AI {requests.size}依頼・{brain.length} API呼び出し。終了：{period.end}</p>
    {row.first_audio_ms !== undefined && <p className="usage-muted">最初の返答まで：{(row.first_audio_ms / 1000).toFixed(2)}秒（入力の受付または発話確定または音声生成の開始から送出まで）</p>}
    {row.silence && <p className="usage-muted">追い発話：希望 {row.silence.opt_in ?? 0} ／ 再生確認 {row.silence.playback ?? 0} ／ 無音通知 {row.silence.notice ?? 0} ／ 出力 {row.followups}</p>}
    {!row.calls?.length ? <p>API呼び出しの記録はありません。</p> : <div className="usage-scroll"><table className="usage-table">
      <thead><tr>{['時刻', 'AI・モデル', '用途', '状態', '使用量', 'API所要', '推定USD'].map(h => <th key={h}>{h}</th>)}</tr></thead>
      <tbody>{row.calls.map(call => <tr key={call.id}>
        <td>{callStamp.format(new Date(call.started_at))}</td>
        <td>{aiNames[call.ai] ?? call.ai}<span className="usage-muted">{call.model}{call.reasoning_effort ? ` (${call.reasoning_effort})` : call.ai === 'brain' ? ' (未記録)' : ''}</span></td>
        <td>{purposeNames[call.purpose] ?? '不明'}<span className="usage-muted">{classNames[call.class] ?? '不明'}{call.web_search && '・Web検索'}</span></td>
        <td>{statusNames[call.status] ?? '不明'}</td>
        <td><CallUsage call={call} /></td>
        <td>{call.elapsed_ms === undefined ? '不明' : (call.elapsed_ms / 1000).toFixed(2) + '秒'}</td>
        <td><CostDisplay value={call.cost_usd} /></td>
      </tr>)}</tbody>
    </table></div>}
  </section>
}

export function UsageScreen({onBack}: {onBack: () => void}) {
  const [report, setReport] = useState<Report | null>(null)
  const [error, setError] = useState('')
  const [detail, setDetail] = useState<UsageRow | null>(null)
  const refresh = useCallback(async () => {
    try { setError(''); setDetail(null); setReport(await requestJSON<Report>('/api/ai-usage', 'AI利用量を取得できませんでした')) }
    catch (e) { setReport(null); setError(e instanceof Error ? e.message : 'AI利用量を取得できませんでした') }
  }, [])
  useEffect(() => { void refresh() }, [refresh])
  const show = async (id: string) => {
    try {setError(''); setDetail((await requestJSON<Report>('/api/ai-usage?' + new URLSearchParams({id}), '詳細を取得できませんでした')).rows[0] ?? null)}
    catch (e) {setError(e instanceof Error ? e.message : '詳細を取得できませんでした')}
  }
  const rows = report?.rows ?? []
  const partial = report !== null && (report.degraded || report.dropped > 0)
  return <PageLayout onBack={onBack}>
    <main className="usage-page">
      <header className="usage-heading">
        <div>
          <h1>AI利用量</h1>
          <p>会話ごとに、どのAIを何回呼び、どれだけ音声時間・トークン・費用を使ったか。</p>
        </div>
        <button onClick={() => void refresh()}>更新</button>
      </header>
      {error && <p role="alert" className="error-banner">{error}</p>}
      {partial && <p role="status">計測の一部を保存できませんでした。表示は部分集計です。</p>}
      <div className="usage-scroll"><table className="usage-table usage-summary-table" aria-label="会話ごとのAI利用量">
        <thead><tr>
          {conversationHeaders.map(label => <th key={label} scope="col">{label}</th>)}
          {featureHeaders.map(label => <th key={label} scope="col">{label}{['通常', 'ツール', '混在・不明'].includes(label) && <span className="usage-muted">入力／出力</span>}</th>)}
        </tr></thead>
        {rows.map(row => {
          const period = formatUsagePeriod(row, partial)
          const groups = activeUsageGroups(row.ai)
          const span = Math.max(1, groups.length)
          const conversationCells = <>
            <td rowSpan={span} className="usage-conversation-cell"><button className="usage-link" onClick={() => void show(row.id)}>{period.startLabel}：{period.start}</button>
              <span className="usage-muted">終了：{period.end}</span>
              <span className="usage-muted">{sourceNames[row.source] ?? '会話'}</span></td>
            <td rowSpan={span} className="usage-conversation-cell" title={row.unknown_cost ? `金額不明：${row.unknown_cost}件` : undefined}><CostDisplay value={row.cost} unknown={row.unknown_cost} /></td>
            {[row.voice, row.text, row.images, row.answers, row.followups].map((n, i) => <td rowSpan={span} className="usage-conversation-cell" key={i}>{n}</td>)}
          </>
          return <tbody key={row.id}>
            {groups.length ? groups.map(({ai, stats}, index) => <tr key={ai}>
              {index === 0 && conversationCells}
              <FeatureCells ai={ai} stats={stats} />
            </tr>) : <tr>{conversationCells}<td colSpan={featureHeaders.length} className="usage-empty-features">AI呼び出しなし</td></tr>}
          </tbody>
        })}
      </table></div>
      {report && rows.length === 0 && <p className="usage-muted">計測された会話はまだありません。計測前の履歴は表示しません。</p>}
      <p className="usage-muted">「＋?」は一部未計測。金額は公式API標準単価のモデル利用分の推定で、検索の別料金・音声合成・外部サービスは含みません。円は 1 USD = {DISPLAY_JPY_PER_USD} 円での参考換算です。用途別トークンは呼び出し全体を分類しています。文字起こしのAPI所要は発話確定から結果受信まで測れた場合のみ表示します。</p>
      {detail && <UsageDetails row={detail} partial={partial} onClose={() => setDetail(null)} />}
    </main>
  </PageLayout>
}
