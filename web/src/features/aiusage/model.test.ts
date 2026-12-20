import {test} from 'node:test'
import {strict as assert} from 'node:assert'
import {formatCache, formatCost, formatFlow} from './model.ts'
import type {Stats} from './model.ts'

test('cache rate divides aggregated token totals, and missing usage is not zero', () => {
  const stats: Stats = {calls: 2, input: {value: 100, unknown: 0}, cache: {value: 30, unknown: 0},
    output: {value: 3, unknown: 0}, cost: .0012, unknown_cost: 0}
  assert.equal(formatCache(stats), '30.0%')
  assert.equal(formatCost(.0012, 1), '$0.0012＋?')
  assert.equal(formatCost(0, 1), '不明')
  stats.cache.unknown = 1
  assert.equal(formatCache(stats), '不明')
  assert.equal(formatCache(undefined), '—')
  assert.equal(formatFlow({input: {value: 12, unknown: 1}, output: {value: 0, unknown: 1}}), '12＋? / 不明')
})
