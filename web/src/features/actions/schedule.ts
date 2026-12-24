import type { Action } from './api.ts'
import { executableActions } from './availability.ts'

// スケジュールは全てeventオブジェクトだけを渡す。サーバーでも同じ定義を検証する。
export function acceptsScheduleEvent(action: Action): boolean {
  if (action.kind === 'builtin' && !action.ai_callable) return false
  const p = action.parameters
  const fields = p.properties
  if (p.type !== 'object' || !fields || typeof fields !== 'object' || Array.isArray(fields)) return false
  const properties = fields as Record<string, unknown>
  const event = properties.event
  return Object.keys(properties).length === 1 && Array.isArray(p.required) && p.required.length === 1 && p.required[0] === 'event'
    && !!event && typeof event === 'object' && 'type' in event && event.type === 'object'
}

export function actionDisplayDescription(action: Action): string {
  return action.short_description || action.name
}

export function scheduleActions(actions: readonly Action[]): Action[] {
  return executableActions(actions).filter(acceptsScheduleEvent)
}
