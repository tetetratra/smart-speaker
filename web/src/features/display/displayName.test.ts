import test from 'node:test'
import assert from 'node:assert/strict'
import { displayNameCookie, parseDisplayName } from './displayName.ts'

test('保存した名前を cookie から取り出す', () => {
  assert.equal(parseDisplayName('theme=dark; display_name=%E3%83%AA%E3%83%93%E3%83%B3%E3%82%B0; other=1'), 'リビング')
  assert.equal(parseDisplayName('theme=dark'), '')
  assert.equal(parseDisplayName('display_name=%E3%83'), '')
})

test('名前は前後の空白を除いて保存し、空なら cookie を消す', () => {
  assert.equal(displayNameCookie(' 寝室 '), 'display_name=%E5%AF%9D%E5%AE%A4; path=/; max-age=34560000; SameSite=Lax')
  assert.equal(displayNameCookie('  '), 'display_name=; path=/; max-age=0; SameSite=Lax')
  assert.equal(parseDisplayName(displayNameCookie('a=b; c').split('; ')[0]), 'a=b; c')
})
