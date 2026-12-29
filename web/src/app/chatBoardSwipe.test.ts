import test from 'node:test'
import assert from 'node:assert/strict'
import { boardSwipeTarget } from './chatBoardSwipe.ts'

test('横スワイプで開閉し、縦スクロールと短いタッチでは変えない', () => {
  assert.equal(boardSwipeTarget(80, 5), true)
  assert.equal(boardSwipeTarget(-80, 5), false)
  assert.equal(boardSwipeTarget(30, 3), undefined)
  assert.equal(boardSwipeTarget(60, 100), undefined)
  assert.equal(boardSwipeTarget(-50, -40), undefined)
})
