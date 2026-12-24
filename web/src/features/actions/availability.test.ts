import test from 'node:test'
import assert from 'node:assert/strict'
import { executableActions } from './availability.ts'
import type { Action } from './api.ts'

const action = (id: string, name: string, kind: Action['kind'], ai_callable: boolean): Action => ({ id, name, kind, ai_callable, parameters: {}, script: '', short_description: '', description: '', tags: [] })

test('AI不可の内蔵・自作でも実行でき、重複している名前の内蔵・自作は両方除外する', () => {
  const actions = [action('a', 'first', 'custom', false), action('b', 'duplicate', 'builtin', false), action('c', 'duplicate', 'custom', true), action('d', 'last', 'builtin', true), {...action('e', 'shadowed', 'builtin', false),name_conflict:true}, action('f','private_builtin','builtin',false)]
  assert.deepEqual(executableActions(actions).map(action => action.id), ['a', 'd', 'f'])
})
