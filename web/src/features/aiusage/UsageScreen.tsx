import React, { useCallback, useEffect, useState } from 'react'
import { PageLayout } from '../../shared/ui/PageLayout'
import { requestJSON } from '../../shared/backend'
import { DISPLAY_JPY_PER_USD, aiNames, classNames, formatCache, formatCost, formatFlow, formatTokens, purposeNames, sourceNames, statusNames } from './model'
import type { Call, Report, Stats, UsageRow } from './model'
import './usage.css'

const stamp = new Intl.DateTimeFormat('ja-JP', {month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit'})
const callStamp = new Intl.DateTimeFormat('ja-JP', {hour: '2-digit', minute: '2-digit', second: '2-digit'})
const summaryHeaders = ['API回数', '入力', 'キャッシュ入力', '率', '出力', '推定USD', '通常', 'ツール', '混在・不明']
const groups = ['realtime', 'brain'] as const

function localDate(date: Date) {
  return [date.getFullYear(), String(date.getMonth() + 1).padStart(2, '0'), String(date.getDate()).padStart(2, '0')].join('-')
}

function CostDisplay({value, unknown = 0}: {value?: number, unknown?: number}) {
  const cost = formatCost(value, unknown)
  return <>{cost.usd}{cost.yen && <span className="usage-muted">{cost.yen}</span>}</>
}

function statsCells(value?: Stats) {
  return [
    value?.calls ?? 0, formatTokens(value?.input), formatTokens(value?.cache), formatCache(value), formatTokens(value?.output),
    <CostDisplay value={value?.cost ?? 0} unknown={value?.unknown_cost} />, formatFlow(value?.by_class?.ordinary),
    formatFlow(value?.by_class?.tool), formatFlow(value?.by_class?.mixed),
  ]
}

function CallUsage({ call }: {call: Call}) {
  const u = call.usage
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

function UsageDetails({ row, onClose }: {row: UsageRow, onClose: () => void}) {
  const brain = row.calls?.filter(call => call.ai === 'brain') ?? []
  const requests = new Set(brain.map(call => call.id.slice(0, call.id.lastIndexOf('/'))))
  return <section className="usage-details" aria-label="呼び出しの詳細">
    <header><h2>{stamp.format(new Date(row.start))} の詳細</h2><button onClick={onClose}>閉じる</button></header>
    <p className="usage-muted">頭脳AI {requests.size}依頼・{brain.length} API呼び出し。終了：{row.end ? stamp.format(new Date(row.end)) : '未確定／対象外'}</p>
    {row.first_audio_ms !== undefined && <p className="usage-muted">最初の返答まで：{(row.first_audio_ms / 1000).toFixed(2)}秒（入力の受付または音声生成の開始から送出まで）</p>}
    {row.silence && <p className="usage-muted">追い発話：希望 {row.silence.opt_in ?? 0} ／ 再生確認 {row.silence.playback ?? 0} ／ 無音通知 {row.silence.notice ?? 0} ／ 出力 {row.followups}</p>}
    {!row.calls?.length ? <p>API呼び出しの記録はありません。</p> : <div className="usage-scroll"><table className="usage-table">
      <thead><tr>{['時刻', 'AI・モデル', '用途', '状態', '使用量', 'API所要', '推定USD'].map(h => <th key={h}>{h}</th>)}</tr></thead>
      <tbody>{row.calls.map(call => <tr key={call.id}>
        <td>{callStamp.format(new Date(call.started_at))}</td>
        <td>{aiNames[call.ai]}<span className="usage-muted">{call.model}</span></td>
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
  const [source, setSource] = useState('')
  const [end, setEnd] = useState(() => localDate(new Date()))
  const [start, setStart] = useState(() => {const d = new Date(); d.setDate(d.getDate() - 6); return localDate(d)})
  const query = useCallback((id?: string) => {
    const from = new Date(start + 'T00:00:00'), to = new Date(end + 'T00:00:00')
    if (!Number.isFinite(+from) || !Number.isFinite(+to)) throw new Error('開始日と終了日を指定してください')
    to.setDate(to.getDate() + 1)
    const params = new URLSearchParams({from: from.toISOString(), to: to.toISOString(), time_zone: Intl.DateTimeFormat().resolvedOptions().timeZone})
    if (id) params.set('id', id)
    return '/api/ai-usage?' + params
  }, [start, end])
  const refresh = useCallback(async () => {
    try { setError(''); setDetail(null); setReport(await requestJSON<Report>(query(), 'AI利用量を取得できませんでした')) }
    catch (e) { setReport(null); setError(e instanceof Error ? e.message : 'AI利用量を取得できませんでした') }
  }, [query])
  useEffect(() => { void refresh() }, [refresh])
  const show = async (id: string) => {
    try {setError(''); setDetail((await requestJSON<Report>(query(id), '詳細を取得できませんでした')).rows[0] ?? null)}
    catch (e) {setError(e instanceof Error ? e.message : '詳細を取得できませんでした')}
  }
  const rows = report?.rows.filter(r => !source || r.source === source || !!r.sources?.[source]) ?? []
  return <PageLayout onBack={onBack}>
    <main className="usage-page">
      <header>
        <h1>AI利用量</h1>
        <p>会話ごとに、どのAIを何回呼び、どれだけトークンと費用を使ったか。</p>
      </header>
      <form className="usage-filter" onSubmit={e => { e.preventDefault(); void refresh() }}>
        <label>開始日 <input type="date" value={start} onChange={e => setStart(e.target.value)} required /></label>
        <label>終了日 <input type="date" value={end} onChange={e => setEnd(e.target.value)} required /></label>
        <label>由来 <select value={source} onChange={e => setSource(e.target.value)}>
          <option value="">すべて</option>
          {Object.entries(sourceNames).map(([id,label]) => <option value={id} key={id}>{label}</option>)}
        </select></label>
        <button type="submit">更新</button>
      </form>
      {error && <p role="alert" className="error-banner">{error}</p>}
      {report && (report.degraded || report.dropped > 0) && <p role="status">計測の一部を保存できませんでした。表示は部分集計です。</p>}
      <div className="usage-scroll"><table className="usage-table" aria-label="会話ごとのAI利用量">
        <thead>
          <tr>
            {['日付・開始時刻', '会話の推定USD', '音声', '文字', '画像', 'AI返答', '追い発話'].map(label => <th rowSpan={2} key={label}>{label}</th>)}
            {groups.map(ai => <th colSpan={summaryHeaders.length} key={ai} scope="colgroup" className={`usage-group usage-group-${ai}`}>{aiNames[ai]}</th>)}
          </tr>
          <tr>{groups.flatMap(ai => summaryHeaders.map((label, i) =>
            <th key={ai + label} scope="col" className={i === 0 ? 'usage-group-edge' : ''}>{label}{i >= 6 && <span className="usage-muted">入力／出力</span>}</th>))}
          </tr>
        </thead>
        <tbody>{rows.map(row => <tr key={row.id}>
          <td><button className="usage-link" onClick={() => void show(row.id)}>{stamp.format(new Date(row.start))}</button>
            <span className="usage-muted">{sourceNames[row.source] ?? '会話'}</span></td>
          <td title={row.unknown_cost ? `金額不明：${row.unknown_cost}件` : undefined}><CostDisplay value={row.cost} unknown={row.unknown_cost} /></td>
          {[row.voice, row.text, row.images, row.answers, row.followups].map((n, i) => <td key={i}>{n}</td>)}
          {groups.flatMap(ai => statsCells(row.ai[ai]).map((x, i) => <td key={ai + i} className={i === 0 ? 'usage-group-edge' : ''}>{x}</td>))}
        </tr>)}</tbody>
      </table></div>
      {report && rows.length === 0 && <p className="usage-muted">この期間に計測された会話はありません。計測前の履歴は表示しません。</p>}
      <p className="usage-muted">「＋?」は一部未計測。金額は公式API標準単価のモデル利用分の推定で、検索の別料金・音声合成・外部サービスは含みません。円は 1 USD = {DISPLAY_JPY_PER_USD} 円での参考換算です。用途別トークンは呼び出し全体を分類しています。</p>
      {detail && <UsageDetails row={detail} onClose={() => setDetail(null)} />}
      {report && Object.keys(report.days).length > 0 && <details className="usage-details">
        <summary>API実行日ごとの推定額（由来の絞り込みは適用しない）</summary>
        <table className="usage-table"><thead><tr><th>日付</th><th>API回数</th><th>推定USD</th></tr></thead>
          <tbody>{Object.entries(report.days).sort(([a], [b]) => b.localeCompare(a)).map(([day, v]) =>
            <tr key={day}><td>{day}</td><td>{v.calls}</td><td><CostDisplay value={v.cost} unknown={v.unknown_cost} /></td></tr>)}</tbody>
        </table>
      </details>}
    </main>
  </PageLayout>
}
