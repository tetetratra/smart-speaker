import test from 'node:test'
import assert from 'node:assert/strict'
import { previousBoards } from './boardHistory.ts'
import type { ConversationRecord } from '../conversation/protocol.ts'
const a = [{ type: 'markdown', text: 'a → b' }]
const b = [{ type: 'html', html: '<p>B</p>' }]
function record(id: string, args: unknown, extra: Partial<ConversationRecord> = {}): ConversationRecord {
  return { id, role: 'tool', source: 'set_whiteboard', text: 'set_whiteboard: ' + JSON.stringify(args) + ' → {}', created_at: '2026-12-27T00:00:00.00000000' + id + 'Z', ...extra }
}
test('成功したボード履歴を時系列に復元し、現行スナップショットと重ねない', () => {
  assert.deepEqual(previousBoards([record('2', {blocks:b}), record('1', {blocks:a})], [{ html: '<p>B</p>', type:'html' }]), [{id:'1',blocks:a}])
})
test('失敗・ウィジェット・無関係な記録を除外する', () => {
  assert.deepEqual(previousBoards([
    record('1', {blocks:a}, {error:'失敗'}),
    record('2', {blocks:a}, {source:'set_widget'}),
    record('3', {blocks:a}, {role:'user'}),
    record('4', {blocks:a}, {text:'壊れた記録'}),
  ], b), [])
})
test('旧形式、空の更新、同じ内容を再更新した履歴を維持する', () => {
  assert.deepEqual(previousBoards([record('1', {content:' abc\\nxyz '}), record('2', {blocks:[]}), record('3', {blocks:b}), record('4', {blocks:b})], b), [
    {id:'1',blocks:[{type:'markdown',text:'abc\nxyz'}]}, {id:'2',blocks:[]}, {id:'3',blocks:b}
  ])
})
test('最新の保存状態が先に届いた場合でも旧ボードは維持する', () => {
  assert.deepEqual(previousBoards([record('1',{blocks:a})], b), [{id:'1',blocks:a}])
})

test('新しい記録が先に届いても、現在の値が変わるまで過去として二重描画しない', () => {
  const records = [record('1', { blocks:a }), record('2', { blocks:b })]
  assert.deepEqual(previousBoards(records, a), [])
  assert.deepEqual(previousBoards(records, b), [{id:'1',blocks:a}])
})

test('Goで保存時に省かれる描画と無関係な引数を比較に含めない', () => {
  assert.deepEqual(previousBoards([record('1', { blocks:[{ ...a[0], extra:'unused' }] })], a), [])
})


test('非表示の内部アクションが更新したボードも復元する', () => {
  assert.deepEqual(previousBoards([record('1', {blocks:a}, {user_already_knows:true}), record('2', {blocks:b})], b), [{id:'1',blocks:a}])
})
