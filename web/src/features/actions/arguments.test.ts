import test from 'node:test'
import assert from 'node:assert/strict'
import { argumentFields, buildArguments, initialFieldValue, needsArguments, needsRawArguments, parseArgumentObject } from './arguments.ts'

test('引数がないアクションは入力を必要としない', () => {
  assert.equal(needsArguments({ type: 'object', properties: {}, additionalProperties: false }), false)
  assert.equal(needsArguments({ type: 'object', properties: { value: { type: 'string' } } }), true)
  assert.equal(needsArguments({ type: 'object', additionalProperties: true }), true)
})

test('型に沿って空文字、0、false、enum、複合JSONを変換し、未指定の任意引数は送信しない', () => {
  const fields = argumentFields({ properties: {
    text: { type: 'string' }, number: { type: 'number' }, bool: { type: 'boolean' }, mode: { enum: ['a', 7] }, event: { type: 'object' }, skip: { type: 'string' }, empty: { type: 'string' }
  }, required: ['text', 'number', 'bool', 'mode', 'event'] })
  assert.deepEqual(buildArguments(fields, {
    text: { provided: true, text: '' }, number: { provided: true, text: '0' }, bool: { provided: true, text: 'false' }, mode: { provided: true, text: '1' }, event: { provided: true, text: '{"a":1}' }, empty: { provided: true, text: '' },
  }), { text: '', number: 0, bool: false, mode: 7, event: { a: 1 }, empty: '' })
})

test('必須数値・enumの未入力は拒否し、JSON全体の入力はオブジェクトに限定する', () => {
  assert.throws(() => buildArguments(argumentFields({ properties: { count: { type: 'integer' } }, required: ['count'] }), { count: { provided: true, text: '1.5' } }), /整数/)
  assert.throws(() => buildArguments(argumentFields({ properties: { mode: { enum: ['a', 'b'] } }, required: ['mode'] }), {}), /選択/)
  assert.deepEqual(parseArgumentObject('{"event":[]}'), { event: [] })
  assert.throws(() => parseArgumentObject('[]'), /オブジェクト/)
  assert.equal(needsRawArguments({ oneOf: [{ type: 'object' }] }), true)
})

test('スキーマのデフォルト値を入力欄に表示するが任意引数は自動送信しない', () => {
  const fields = argumentFields({ properties: { flag: { type: 'boolean', default: false }, mode: { enum: [false, true], default: true } }, required: ['flag'] })
  assert.deepEqual(initialFieldValue(fields[0]), { provided: true, text: 'false' })
  assert.deepEqual(initialFieldValue(fields[1]), { provided: false, text: '1' })
  assert.deepEqual(buildArguments(fields, {}), { flag: false })
})
