import type { Schedule, Trigger } from './api.ts'

const weekdays = ['日', '月', '火', '水', '木', '金', '土']
const pad = (value: number) => String(value).padStart(2, '0')

// cronのリスト・範囲・間隔指定は、含まれる最も早い時刻で並べる。
function firstCronValue(field: string, max: number): number {
  for (let value = 0; value <= max; value++) {
    if (field.split(',').some(part => {
      const match = /^(\*|\d+(?:-\d+)?)(?:\/(\d+))?$/.exec(part)
      if (!match) return false
      const step = Number(match[2] ?? 1)
      const range = match[1] === '*' ? [0, max] : match[1].split('-').map(Number)
      const start = range[0]
      const end = range[1] ?? (match[2] ? max : start)
      return step > 0 && value >= start && value <= end && (value - start) % step === 0
    })) return value
  }
  return Infinity
}

export function compareSchedules(a: Schedule, b: Schedule): number {
  const rank = (schedule: Schedule) => schedule.trigger.cron ? 0 : schedule.trigger.source ? 2 : 1
  const group = rank(a) - rank(b)
  if (group) return group
  if (a.trigger.cron && b.trigger.cron) {
    const firstTime = (cron: string) => {
      const [minute = '', hour = ''] = cron.trim().split(/\s+/)
      return firstCronValue(hour, 23) * 60 + firstCronValue(minute, 59)
    }
    const difference = firstTime(a.trigger.cron) - firstTime(b.trigger.cron)
    if (difference && !Number.isNaN(difference)) return difference
  } else if (rank(a) === 1) {
    const difference = Date.parse(a.trigger.at ?? a.next_run_at ?? '') - Date.parse(b.trigger.at ?? b.next_run_at ?? '')
    if (difference && !Number.isNaN(difference)) return difference
  }
  const condition = (schedule: Schedule) => schedule.trigger.cron ?? (schedule.trigger.source ? schedule.trigger.source + '/' + (schedule.trigger.title ?? '') : '')
  return condition(a).localeCompare(condition(b), 'ja', { numeric: true }) ||
    (a.trigger.timezone ?? 'Asia/Tokyo').localeCompare(b.trigger.timezone ?? 'Asia/Tokyo') ||
    a.action_id.localeCompare(b.action_id, 'ja') || a.id.localeCompare(b.id)
}

// formatDateTime は日時を「11/23(日) 8:05」の形にする。読めなければそのまま返す。
export function formatDateTime(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return `${date.getMonth() + 1}/${date.getDate()}(${weekdays[date.getDay()]}) ${date.getHours()}:${pad(date.getMinutes())}`
}

// describeCron はよく使う形の cron だけ読みやすくし、それ以外は式をそのまま返す。
export function describeCron(cron: string): string {
  const fields = cron.trim().split(/\s+/)
  if (fields.length !== 5) return cron
  const [minute, hour, dom, month, dow] = fields
  if (!/^\d+$/.test(minute) || !/^\d+$/.test(hour) || dom !== '*' || month !== '*') return cron
  const time = `${Number(hour)}:${pad(Number(minute))}`
  if (dow === '*') return `毎日 ${time}`
  if (dow === '1-5') return `平日 ${time}`
  if (dow === '0,6' || dow === '6,0') return `土日 ${time}`
  if (/^[0-7](,[0-7])*$/.test(dow)) return `毎週${dow.split(',').map(day => weekdays[Number(day) % 7]).join('・')} ${time}`
  return cron
}

// describeTrigger は一覧に出すスケジュールの説明を返す。
export function describeTrigger(schedule: Schedule): string {
  if (schedule.trigger.cron) return describeCron(schedule.trigger.cron)
  if (schedule.trigger.source) return `記録: ${schedule.trigger.source}${schedule.trigger.title ? " / " + schedule.trigger.title : ""}`
  if (schedule.trigger.at) return formatDateTime(schedule.trigger.at)
  return ''
}

export type TriggerKind = 'cron' | 'at' | 'source'

// triggerKind は編集画面で選ぶ実行のきっかけを返す。
export function triggerKind(trigger: Trigger): TriggerKind {
  if (trigger.cron !== undefined) return 'cron'
  if (trigger.source !== undefined) return 'source'
  return 'at'
}
