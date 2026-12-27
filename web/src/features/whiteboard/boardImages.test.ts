import { test } from 'node:test'
import assert from 'node:assert/strict'
import { isConversationImagePath, loadConversationImage } from './boardImages.ts'
const path = '/api/conversation/images/00000000-0000-4000-8000-000000000001'
const origin = 'https://speaker.invalid'
const resolve = (p: string) => origin + p
const dataURL = 'data:image/png;base64,YQ=='
const encode = async () => dataURL

test('同一サーバーの正規画像パスだけを許可する', () => {
  assert.equal(isConversationImagePath(path), true)
  for (const value of [null, '/settings', '/api/conversation/images/invalid', 'https://evil.invalid' + path, '//evil.invalid' + path,
    path + '?q=1', path + '#a', path + '/..', path + '\n', path.replace('000001', '00000A')]) assert.equal(isConversationImagePath(value), false, String(value))
})

test('親画面で画像を取得してデータURLに変換する。404・不正URL・リダイレクト・異なる形式は無表示', async () => {
  const controller = new AbortController()
  let calls = 0
  const get: typeof fetch = async (input, opts) => {
    calls++
    assert.equal(input, resolve(path))
    assert.equal(opts?.redirect, 'error')
    assert.equal(opts?.signal, controller.signal)
    assert.equal(opts?.method, 'GET')
    return new Response(new Blob(['image'], { type: 'image/png' }))
  }
  assert.equal(await loadConversationImage(path, resolve, controller.signal, get, encode), dataURL)
  assert.equal(await loadConversationImage('/settings', resolve, controller.signal, get, encode), undefined)
  assert.equal(calls, 1)
  for (const response of [new Response('not found', { status: 404 }), new Response('text', { headers: { 'Content-Type': 'text/html' } }), new Response(new Blob(['svg'], { type: 'image/svg+xml' }))]) {
    assert.equal(await loadConversationImage(path, resolve, controller.signal, async () => response, encode), undefined)
  }
  assert.equal(await loadConversationImage(path, resolve, controller.signal, async () => { throw new Error('redirect') }, encode), undefined)
  controller.abort()
  assert.equal(await loadConversationImage(path, resolve, controller.signal, get, encode), undefined)
})
