import test from 'node:test'
import assert from 'node:assert/strict'
import { groupBoardBlocks } from './boardGroups.ts'

test('既存のBlock Kitブロックは一つのグループにまとめる', () => {
  const blocks = [{ type: 'markdown', text: 'タイトル' }, { type: 'image', image_url: 'https://example.invalid/a.png' }]
  assert.deepEqual(groupBoardBlocks(blocks), [{ kind: 'blocks', blocks }])
})

test('HTMLとBlock Kitの並び順を維持する', () => {
  const first = { type: 'markdown', text: '見出し' }
  const second = { type: 'markdown', text: '補足' }
  const html = '<p>HTML</p>'
  const blocks = [first, { type: 'html', html }, second, { type: 'html', html: '<svg/>' }]
  assert.deepEqual(groupBoardBlocks(blocks), [
    { kind: 'blocks', blocks: [first] }, { kind: 'html', html },
    { kind: 'blocks', blocks: [second] }, { kind: 'html', html: '<svg/>' },
  ])
  assert.equal(blocks.length, 4)
})

test('無効なHTMLブロックは描画しない', () => {
  assert.deepEqual(groupBoardBlocks([{ type: 'html' }, { type: 'html', html: 1 }]), [])
})
