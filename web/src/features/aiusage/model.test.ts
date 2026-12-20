import {test} from 'node:test'
import {strict as assert} from 'node:assert'
import {formatCache, formatCost, formatFlow} from './model.ts'
import type {Stats} from './model.ts'

test('cache rate divides aggregated token totals, and missing usage is not zero', () => {
  const stats: Stats = {calls: 2, input: {value: 100, unknown: 0}, cache: {value: 30, unknown: 0},
    output: {value: 3, unknown: 0}, cost: .0012, unknown_cost: 0}
  assert.equal(formatCache(stats), '30.0%')
  stats.cache.unknown = 1
  assert.equal(formatCache(stats), '不明')
  assert.equal(formatCache(undefined), '—')
  assert.equal(formatFlow({input: {value: 12, unknown: 1}, output: {value: 0, unknown: 1}}), '12＋? / 不明')
})

test('USDは小数2桁、円は丸める前のUSDから計算して整数に丸める', () => {
  assert.deepEqual(formatCost(.0123, 0), {usd: '$0.01', yen: '(2円)'})
  assert.deepEqual(formatCost(.02999, 0), {usd: '$0.03', yen: '(5円)'})
  assert.deepEqual(formatCost(.004, 0), {usd: '$0.00', yen: '(1円)'})
  assert.deepEqual(formatCost(0, 0), {usd: '$0.00', yen: '(0円)'})
})

test('不明分を残し、円も既知の小計だけを表示する', () => {
  assert.deepEqual(formatCost(.007122, 1), {usd: '$0.01＋?', yen: '(1円)'})
  assert.deepEqual(formatCost(0, 1), {usd: '不明'})
  assert.deepEqual(formatCost(undefined, 0), {usd: '不明'})
})
