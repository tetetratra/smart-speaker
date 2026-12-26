import test from 'node:test'
import assert from 'node:assert/strict'
import { screenOrientationMedia } from './screenOrientationMedia.ts'

test('縦横の条件を画面の向きに合わせる', () => {
  assert.equal(screenOrientationMedia('(orientation: portrait)', true), '(min-width: 0px)')
  assert.equal(screenOrientationMedia('(orientation: portrait)', false), '(max-width: -1px)')
  assert.equal(screenOrientationMedia('(orientation: landscape)', true), '(max-width: -1px)')
  assert.equal(screenOrientationMedia('(orientation: landscape)', false), '(min-width: 0px)')
})

test('幅の条件と否定・複数条件の論理を維持する', () => {
  assert.equal(screenOrientationMedia('screen and (min-width: 500px) and (orientation: portrait), not (orientation: landscape)', true),
    'screen and (min-width: 500px) and (min-width: 0px), not (max-width: -1px)')
  assert.equal(screenOrientationMedia('(not (orientation: portrait)) or (orientation: landscape)', false),
    '(not (max-width: -1px)) or (min-width: 0px)')
})

test('大文字と空白に対応し、向き以外の条件は変えない', () => {
  assert.equal(screenOrientationMedia('( ORIENTATION : PORTRAIT )', true), '(min-width: 0px)')
  const media = 'print, (max-width: 640px) and (prefers-color-scheme: dark)'
  assert.equal(screenOrientationMedia(media, true), media)
})
