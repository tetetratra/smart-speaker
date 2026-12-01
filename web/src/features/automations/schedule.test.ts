import test from 'node:test'
import assert from 'node:assert/strict'
import { compareJobs, describeCron, describeSchedule, formatDateTime, scheduleKind } from './schedule.ts'
import type { Job } from './api.ts'

test('よく使う形の cron を読みやすくする', () => {
  assert.equal(describeCron('0 8 * * *'), '毎日 8:00')
  assert.equal(describeCron('5 7 * * 1-5'), '平日 7:05')
  assert.equal(describeCron('30 9 * * 6,0'), '土日 9:30')
  assert.equal(describeCron('0 21 * * 1,3,7'), '毎週月・水・日 21:00')
})

test('読みやすくできない cron は式のまま返す', () => {
  assert.equal(describeCron('*/5 * * * *'), '*/5 * * * *')
  assert.equal(describeCron('0 8 1 * *'), '0 8 1 * *')
  assert.equal(describeCron('0 8 * *'), '0 8 * *')
})

test('日時を月日・曜日・時刻にする', () => {
  // 2026-11-23 は月曜日。端末のタイムゾーンによらないよう、ローカル時刻で作る。
  assert.equal(formatDateTime(new Date(2026, 10, 23, 8, 5).toISOString()), '11/23(月) 8:05')
  assert.equal(formatDateTime('not a date'), 'not a date')
})

test('予約の種類と説明を決める', () => {
  const job = (schedule: Job['schedule']): Job => ({ id: 'j', name: 'n', script: '', schedule, last_status: '' })
  assert.equal(describeSchedule(job({ cron: '0 8 * * *' })), '毎日 8:00')
  assert.equal(describeSchedule(job({ source: 'temperature' })), '記録: temperature')
  assert.equal(scheduleKind({ cron: '' }), 'cron')
  assert.equal(scheduleKind({ source: '' }), 'source')
  assert.equal(scheduleKind({ at: '' }), 'at')
  assert.equal(scheduleKind({}), 'at')
})

test('発火条件で分類し、繰り返しは次回日付や曜日を問わず時刻順にする', () => {
  const job = (id: string, schedule: Job['schedule'], next_run_at?: string): Job => ({ id, name: id, script: '', schedule, next_run_at, last_status: '' })
  const jobs = [
    job('場所', { source: 'user_location' }),
    job('19時', { cron: '0 19 * * 1-5' }),
    job('一度後', { at: '2026-12-02T08:00:00+09:00' }),
    job('10時半', { cron: '30 10 * * *' }),
    job('一度先', { at: '2026-12-01T08:00:00+09:00' }),
    job('0時', { cron: '0 0 * * *' }, '2026-12-02T00:00:00+09:00'),
    job('8時', { cron: '0 8 * * 1' }, '2026-12-07T08:00:00+09:00'),
    job('温度', { source: 'switchbot_temperature' }),
    job('10時', { cron: '0 10 * * *' }),
  ]
  assert.deepEqual([...jobs].sort(compareJobs).map(j => j.id), ['0時', '8時', '10時', '10時半', '19時', '一度先', '一度後', '温度', '場所'])
  assert.equal(jobs[0].id, '場所')
})

test('複数時刻・範囲・間隔指定のcronは最初の時刻で比較し、同時刻は発火条件で揃える', () => {
  const job = (cron: string): Job => ({ id: cron, name: cron, script: '', schedule: { cron }, last_status: '' })
  const jobs = ['30 9,8 * * *', '*/15 9-17 * * *', '0 10 * * *', '0 9 * * 1-5', '0 9 * * *'].map(job)
  assert.deepEqual(jobs.sort(compareJobs).map(j => j.id), ['30 9,8 * * *', '*/15 9-17 * * *', '0 9 * * *', '0 9 * * 1-5', '0 10 * * *'])
})
