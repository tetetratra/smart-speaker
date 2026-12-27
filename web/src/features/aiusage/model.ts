export type NumberStat = {value: number, unknown: number}
export type Flow = {input: NumberStat, output: NumberStat}
export type Stats = {
  duration?: {seconds: number, unknown: number},
  calls: number, models?: string[], model_reasoning_efforts?: Record<string, string[]>, unknown_model?: number, input: NumberStat, output: NumberStat, cache: NumberStat,
  cost: number, unknown_cost: number, by_class?: Record<string, Flow>,
}
type Tokens = {text_tokens?: number, audio_tokens?: number, image_tokens?: number}
type InputDetails = Tokens & {cached_tokens?: number, cache_write_tokens?: number, cached_tokens_details?: Tokens,
  cache_write_tokens_details?: {ttl_30m_tokens?: number, ttl_12h_tokens?: number}}
type Usage = {
  duration_seconds?: number, input_tokens?: number, output_tokens?: number, input_token_details?: InputDetails, input_tokens_details?: InputDetails,
  output_token_details?: Tokens, output_tokens_details?: {reasoning_tokens?: number}
}
export type Call = {
  id: string, ai: string, model: string, reasoning_effort?: string, purpose: string, status: string, class: string, started_at: string,
  elapsed_ms?: number, usage?: Usage, cost_usd?: number, web_search?: boolean, rate_version?: string,
}
export type UsageRow = {
  id: string, start: string, end?: string, source: string,
  voice: number, text: number, images: number, answers: number, followups: number, cost: number, unknown_cost: number,
  ai: Record<string, Stats>, calls?: Call[], silence?: Record<string, number>, first_audio_ms?: number,
}
export type Report = {rows: UsageRow[], dropped: number, degraded: boolean}

const stamp = new Intl.DateTimeFormat('ja-JP', {month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit'})
const conversationSources = new Set(['voice', 'text', 'tap', 'reminder'])
const aggregateSources = new Set(['outside', 'unattributed', 'memory'])

function timeLabel(value: string) {
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '不明' : stamp.format(date)
}

export function formatUsagePeriod(row: Pick<UsageRow, 'source' | 'start' | 'end'>, partial = false) {
  const aggregate = aggregateSources.has(row.source)
  return {
    startLabel: aggregate ? '最初' : '開始',
    start: timeLabel(row.start),
    end: row.end ? timeLabel(row.end) : aggregate ? '対象外' : !partial && conversationSources.has(row.source) ? '集計中' : '不明',
  }
}

const count = new Intl.NumberFormat('ja-JP')
export const DISPLAY_JPY_PER_USD = 160
const usd = new Intl.NumberFormat('en-US', {style: 'currency', currency: 'USD', minimumFractionDigits: 2, maximumFractionDigits: 2})
const yen = new Intl.NumberFormat('ja-JP', {maximumFractionDigits: 0})

export const formatTokens = (stat?: NumberStat) =>
  !stat ? '0' : stat.unknown ? (stat.value ? count.format(stat.value) + '＋?' : '不明') : count.format(stat.value)
export function formatCost(value: number | undefined, unknown: number) {
  if (value === undefined || unknown > 0 && value === 0) return {usd: '不明'}
  return {
    usd: usd.format(value) + (unknown > 0 ? '＋?' : ''),
    yen: `(${yen.format(value * DISPLAY_JPY_PER_USD)}円)`,
  }
}
export function usageModelLabels(stats?: Pick<Stats, 'calls' | 'models' | 'model_reasoning_efforts' | 'unknown_model'>) {
  if (!stats?.calls) return ['なし']
  const models = (stats.models ?? []).map(model => {
    const efforts = stats.model_reasoning_efforts?.[model] ?? []
    return efforts.length ? model + ' (' + efforts.map(effort => effort || '未記録').join(', ') + ')' : model
  })
  return stats.unknown_model || !models.length ? [...models, '不明'] : models
}

// 会話ごとに実際に呼び出したAIだけ並べる。失敗などでトークン0・不明でも呼び出しは残す。
const groupOrder = ['transcription', 'decision', 'brain', 'realtime', 'memory', 'phrase_generation']
export function activeUsageGroups(ai: UsageRow['ai']) {
  const keys = [...groupOrder, ...Object.keys(ai).filter(key => !groupOrder.includes(key))]
  return keys.flatMap(key => ai[key]?.calls > 0 ? [{ ai: key, stats: ai[key] }] : [])
}

// 文字起こしは時間課金。他のAIと異なりトークン・キャッシュ・用途別内訳は表示しない。
export function usageMetricCells(ai: string, stats: Stats) {
  if (ai === 'transcription') return [formatDuration(stats.duration), '', '', '', '', '', '', '']
  return ['', formatTokens(stats.input), formatTokens(stats.cache), formatCache(stats), formatTokens(stats.output),
    formatFlow(stats.by_class?.ordinary), formatFlow(stats.by_class?.tool), formatFlow(stats.by_class?.mixed)]
}

export const formatCache = (stats?: Stats) => {
  if (!stats || !stats.input.value && !stats.input.unknown) return '—'
  if (stats.input.unknown || stats.cache.unknown) return '不明'
  return (100 * stats.cache.value / stats.input.value).toFixed(1) + '%'
}
export const formatFlow = (flow?: Flow) => flow ? formatTokens(flow.input) + ' / ' + formatTokens(flow.output) : '0 / 0'

export const aiNames: Record<string, string> = {transcription: '文字起こし', decision: '判断AI', realtime: '旧会話AI', brain: '頭脳AI', memory: '自動メモリ化', phrase_generation: '定型文の口調生成'}
export const formatDuration = (duration?: Stats['duration']) => duration ? (duration.unknown && !duration.seconds ? '不明' : duration.seconds.toLocaleString('ja-JP', {maximumFractionDigits: 2}) + '秒' + (duration.unknown ? '＋?' : '')) : '0秒'
export const sourceNames: Record<string, string> = {
  voice: '音声', text: '文字入力', tap: '半覚醒', reminder: 'リマインダー', outside: '会話外', unattributed: '紐付け不明', memory: '自動メモリ化',
}
export const classNames: Record<string, string> = {ordinary: '通常', tool: 'ツール処理', mixed: '混在・不明'}
export const statusNames: Record<string, string> = {
  pending: '結果未受信', completed: '完了', delegated: '委譲', empty: '書き起こしなし', no_reply: '無応答',
  failed: '失敗', incomplete: '未完了', cancelled: '取消', invalid: '形式不正', refusal: '拒否', send_error: '送信失敗', tool_call: 'ツール選択',
}
export const purposeNames: Record<string, string> = {
  voice: '音声応答', voice_transcription: '音声文字起こし', voice_decision: '振り分けと定型文の選択', voice_route: '振り分けと難易度の選択', voice_phrase: '一次応答文の選択', phrase_generation: '起動時の口調変換', answer: '返答', tool_step: 'ツール後の生成', reminder: 'リマインダー', silence: '無音通知',
  background: '後続・背景処理', memory: '記憶の整理',
}
