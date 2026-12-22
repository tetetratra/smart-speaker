import {test} from 'node:test'
import {strict as assert} from 'node:assert'
import {formatCache, formatCost, formatFlow, formatUsagePeriod, usageModelLabels} from './model.ts'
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

test('日をまたぐ会話には開始と実際の終了をそれぞれ日付付きで表示する', () => {
  const start = new Date(2026, 11, 20, 23, 54, 32).toISOString()
  const end = new Date(2026, 11, 21, 0, 24, 33).toISOString()
  assert.deepEqual(formatUsagePeriod({source: 'voice', start, end}), {
    startLabel: '開始', start: '12/20 23:54:32', end: '12/21 00:24:33',
  })
})

test('終了のない会話、会話外の集計、未計測を区別する', () => {
  const start = '2026-12-20T00:00:00Z'
  assert.equal(formatUsagePeriod({source: 'text', start}).end, '集計中')
  assert.equal(formatUsagePeriod({source: 'text', start}, true).end, '不明')
  assert.equal(formatUsagePeriod({source: 'other', start}).end, '不明')
  assert.equal(formatUsagePeriod({source: 'voice', start, end: 'invalid'}).end, '不明')
  for (const source of ['outside', 'unattributed', 'memory']) {
    const period = formatUsagePeriod({source, start})
    assert.equal(period.startLabel, '最初')
    assert.equal(period.end, '対象外')
  }
})

test('呼び出しなし、モデル不明、複数IDと一部不明を分ける', () => {
  const models = ['gpt-6-luna', 'gpt-6.3-astra']
  assert.deepEqual(usageModelLabels(undefined), ['なし'])
  assert.deepEqual(usageModelLabels({calls: 3}), ['不明'])
  assert.deepEqual(usageModelLabels({calls: 3, models}), models)
  assert.deepEqual(usageModelLabels({calls: 3, models, unknown_model: 1}), [...models, '不明'])
})

test('文字起こしは課金音声時間を表し、不明分を0と混同しない', async () => {
  const {formatDuration} = await import('./model.ts')
  assert.equal(formatDuration({seconds: 12.34, unknown: 0}), '12.34秒')
  assert.equal(formatDuration({seconds: 12, unknown: 1}), '12秒＋?')
  assert.equal(formatDuration({seconds: 0, unknown: 1}), '不明')
})
