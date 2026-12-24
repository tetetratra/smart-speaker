import test from 'node:test'
import assert from 'node:assert/strict'
import { filterActions } from './filter.ts'
import type { Action } from './api.ts'

const action = (name: string, kind: Action['kind'], description: string): Action => ({ id: name, name, kind, description, short_description: '', script: '', parameters: {}, ai_callable: true })
const actions = [
  action('leave_home', 'custom', '外出時に照明を消す'),
  action('calendar__search_events', 'builtin', '予定を検索'),
  action('arrive_home', 'custom', '帰宅時に照明をつける'),
  action('calendar__list_events', 'builtin', '予定を取得'),
]

test('一覧の従来の並び順を維持し、元の配列は変更しない', () => {
  assert.deepEqual(filterActions(actions, '', 'all').map(a => a.name), ['calendar__list_events', 'calendar__search_events', 'arrive_home', 'leave_home'])
  assert.equal(actions[0].name, 'leave_home')
})
test('名前は大小文字を区別せず、説明も部分一致で絞り込む', () => {
  assert.equal(filterActions(actions, ' CALENDAR ', 'all').length, 2)
  assert.equal(filterActions(actions, '照明', 'all').length, 2)
})
test('種類と検索語を組み合わせて絞り込む', () => {
  assert.deepEqual(filterActions(actions, '照明', 'custom').map(a => a.name), ['arrive_home', 'leave_home'])
  assert.deepEqual(filterActions(actions, '照明', 'builtin'), [])
  assert.equal(filterActions(actions, ' ', 'builtin').length, 2)
})
