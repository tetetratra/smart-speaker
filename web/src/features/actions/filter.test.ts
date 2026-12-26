import test from 'node:test'
import assert from 'node:assert/strict'
import { filterActions, filtersFromSearch, searchWithFilters, tagsFromActions, parseTags } from './filter.ts'
import type { Action } from './api.ts'

const action = (name: string, kind: Action['kind'], description: string): Action => ({ id: name, name, kind, description, short_description: '', tags: [], script: '', parameters: {}, ai_callable: true })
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

test('タグは完全一致し、AI可否・種類・検索と組み合わせる', () => {
  const tagged = [{ ...actions[0], tags: ['照明', '外出'], ai_callable: false }, { ...actions[2], tags: ['照明'], ai_callable: true }]
  assert.deepEqual(filterActions(tagged, '照明', 'custom', '照明', 'restricted').map(a => a.name), ['leave_home'])
  assert.deepEqual(filterActions(tagged, '照明', 'all', '照', 'all'), [])
  assert.deepEqual(filterActions(tagged, '', 'all', '外出', 'callable'), [])
})

test('タグを重複なく取得し、クエリから選択条件を復元する', () => {
  const tagged = [{ ...actions[0], tags: ['SwitchBotシーン', '外出'] }, { ...actions[1], tags: ['外出'] }]
  assert.equal(tagsFromActions(tagged).length, 2)
  assert.deepEqual(parseTags(' SwitchBotシーン \n外出\n外出\n\nタグ,名称'), ['SwitchBotシーン', '外出', 'タグ,名称'])
  const state = { query: '照明', tag: 'SwitchBotシーン', kind: 'custom', ai: 'restricted' } as const
  const search = searchWithFilters('?ui=actions&device=bedroom', state)
  assert.deepEqual(filtersFromSearch(search), state)
  assert.equal(new URLSearchParams(search).get('device'), 'bedroom')
  assert.equal(new URLSearchParams(search).get('ui'), 'actions')
  assert.equal(searchWithFilters(search, { query: '', tag: '', kind: 'all', ai: 'all' }), 'ui=actions&device=bedroom')
})

test('内蔵ツールと自作アクションの共通タグで絞り込む', () => {
  const tagged = [
    { ...actions[0], tags: ['生活', '情報'] },
    { ...actions[1], tags: ['情報', 'MCP'] },
    actions[2],
  ]
  assert.deepEqual(filterActions(tagged, '', 'all', '情報').map(a => a.name), ['calendar__search_events', 'leave_home'])
  assert.deepEqual(filterActions(tagged, '', 'builtin', '情報').map(a => a.name), ['calendar__search_events'])
  assert.equal(tagsFromActions(tagged).filter(tag => tag === '情報').length, 1)
})
