import test from 'node:test'
import assert from 'node:assert/strict'
import { boardScrollPosition, type BoardScrollState } from './boardScroll.ts'

test('自動スクロールの途中に画像が読み込まれて最新位置が変わっても追従を維持する', () => {
  const moving: BoardScrollState = { following: true, behavior: 'smooth', target: 1603 }
  assert.deepEqual(boardScrollPosition(moving, 669, 1603), moving)
  assert.deepEqual(boardScrollPosition(moving, 1603, 2741), moving)
  const retargeted = { ...moving, target: 2741 }
  assert.deepEqual(boardScrollPosition(retargeted, 2741, 2741), { following: true, behavior: 'auto', target: 2741 })
})

test('画像の読み込みと同時に以前の自動移動先のイベントが届いても追従する', () => {
  const settled: BoardScrollState = { following: true, behavior: 'auto', target: 414 }
  assert.deepEqual(boardScrollPosition(settled, 414, 1551), settled)
})

test('自動移動以外で過去を閲覧したら追従を止め、最新に戻ったら追従を再開する', () => {
  const settled: BoardScrollState = { following: true, behavior: 'auto', target: 1000 }
  const manual = { following: false, behavior: 'auto', target: 1000 }
  assert.deepEqual(boardScrollPosition(settled, 250, 1000), manual)
  assert.deepEqual(boardScrollPosition(manual as BoardScrollState, 250, 1500), { ...manual, target: 1500 })
  assert.deepEqual(boardScrollPosition(manual as BoardScrollState, 1500, 1500), { following: true, behavior: 'auto', target: 1500 })
})
