import { requestJSON } from '../../shared/backend'

export type Trigger = { cron?: string; at?: string; after_seconds?: number; source?: string; title?: string; timezone?: string }
export type ScheduleSpec = { name: string; script: string; trigger: Trigger }
// TriggerSource は「記録が届いたとき」のスケジュールで選べる記録の種類。
export type TriggerSource = { name: string; description: string }
export type Schedule = ScheduleSpec & { id: string; next_run_at?: string; last_run_at?: string; last_status: string; last_error?: string }

export function listSchedules(signal?: AbortSignal): Promise<{ schedules: Schedule[]; sources: TriggerSource[] }> {
  return requestJSON('/api/schedules', 'スケジュールを取得できませんでした', { signal })
}

export async function createSchedule(spec: ScheduleSpec): Promise<void> {
  await requestJSON('/api/schedules', 'スケジュールを追加できませんでした', { method: 'POST', body: spec })
}

export async function updateSchedule(id: string, spec: ScheduleSpec): Promise<void> {
  await requestJSON(`/api/schedules/${encodeURIComponent(id)}`, 'スケジュールを更新できませんでした', { method: 'PUT', body: spec })
}

export async function deleteSchedule(id: string): Promise<void> {
  await requestJSON(`/api/schedules/${encodeURIComponent(id)}`, 'スケジュールを削除できませんでした', { method: 'DELETE' })
}

export async function testSchedule(id: string, event?: Record<string, unknown>): Promise<void> {
  await requestJSON(`/api/schedules/${encodeURIComponent(id)}/test`, 'スケジュールのテストに失敗しました', {
    method: 'POST', body: event ? { event } : {},
  })
}
