import test from 'node:test'
import assert from 'node:assert/strict'
import type { ConversationRecord } from './protocol.ts'
import { activeRecords } from './useActiveConversation.ts'

function record(id: string): ConversationRecord {
  return { id, role: 'tool', source: 'set_whiteboard', created_at: '2026-12-27T00:00:00Z' }
}
test('退避済みの過去記録をWebSocket側が保持していても、取得開始後の新しい記録だけを重ねる', () => {
  const archived = record('archived')
  const active = record('active')
  const latest = record('latest')
  const baseline = new Map([[archived.id, archived], [active.id, active]])
  const merged = activeRecords({records:[active],baseline}, new Map([...baseline, [latest.id, latest]]))
  assert.deepEqual([...merged.keys()], ['active', 'latest'])
})
