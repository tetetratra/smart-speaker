import test from 'node:test'
import assert from 'node:assert/strict'
import { atTextEdge, directionalIndex, keepsArrowKey, type FocusRect } from './remoteNavigation.ts'

const rect = (left: number, top: number, width = 40, height = 30): FocusRect => ({ left, top, right: left + width, bottom: top + height })

test('同じ行のボタンを、斜めの近いボタンより優先する', () => {
  assert.equal(directionalIndex(rect(0, 0), [rect(45, 40), rect(100, 0)], 'ArrowRight'), 1)
})

test('上下左右とも進行方向にある最も近い部品を選ぶ', () => {
  const current = rect(100, 100)
  const items = [rect(100, 0), rect(100, 200), rect(0, 100), rect(200, 100), rect(100, 300)]
  for (const [direction, expected] of [['ArrowUp', 0], ['ArrowDown', 1], ['ArrowLeft', 2], ['ArrowRight', 3]] as const) {
    assert.equal(directionalIndex(current, items, direction), expected)
  }
})

test('大きな表示領域へも移動でき、反対方向には折り返さない', () => {
  assert.equal(directionalIndex(rect(500, 80), [rect(0, 0, 450, 400)], 'ArrowLeft'), 0)
  assert.equal(directionalIndex(rect(500, 80), [rect(0, 0, 450, 400)], 'ArrowRight'), -1)
  assert.equal(directionalIndex(rect(0, 0), [], 'ArrowDown'), -1)
})

test('画面外の下方にも移動できる', () => {
  assert.equal(directionalIndex(rect(0, 600), [rect(0, 1600)], 'ArrowDown'), 0)
})

test('文字と音量の左右操作を保ち、上下は画面の移動に使う', () => {
  for (const type of ['text', 'search', 'password', 'range']) {
    assert.equal(keepsArrowKey('INPUT', type, false, 'ArrowLeft'), true)
    assert.equal(keepsArrowKey('INPUT', type, false, 'ArrowRight'), true)
    assert.equal(keepsArrowKey('INPUT', type, false, 'ArrowDown'), false)
  }
})

test('複数行・選択肢・数値・編集領域の矢印操作を奪わない', () => {
  for (const direction of ['ArrowUp', 'ArrowDown', 'ArrowLeft', 'ArrowRight'] as const) {
    assert.equal(keepsArrowKey('TEXTAREA', '', false, direction), true)
    assert.equal(keepsArrowKey('SELECT', '', false, direction), true)
    assert.equal(keepsArrowKey('INPUT', 'number', false, direction), true)
    assert.equal(keepsArrowKey('DIV', '', true, direction), true)
    assert.equal(keepsArrowKey('INPUT', 'checkbox', false, direction), false)
    assert.equal(keepsArrowKey('BUTTON', '', false, direction), false)
  }
})

test('文字入力の先頭・末尾でだけ隣の部品へ移り、選択中の文字は編集に残す', () => {
  assert.equal(atTextEdge('ArrowLeft', 0, 0, 6), true)
  assert.equal(atTextEdge('ArrowRight', 6, 6, 6), true)
  assert.equal(atTextEdge('ArrowLeft', 5, 5, 6), false)
  assert.equal(atTextEdge('ArrowRight', 0, 6, 6), false)
  assert.equal(atTextEdge('ArrowDown', 6, 6, 6), false)
  assert.equal(atTextEdge('ArrowLeft', null, null, 6), false)
})
