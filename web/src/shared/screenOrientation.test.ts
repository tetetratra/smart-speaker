import test from 'node:test'
import assert from 'node:assert/strict'
import { effectiveOrientation, parseOrientationPreference } from './screenOrientation.ts'

test('保存値のない端末と無効な値は従来どおり端末に従う', () => {
  assert.equal(parseOrientationPreference(null), 'auto')
  assert.equal(parseOrientationPreference('unknown'), 'auto')
  assert.equal(parseOrientationPreference('auto'), 'auto')
  assert.equal(effectiveOrientation('auto', true), 'portrait')
  assert.equal(effectiveOrientation('auto', false), 'landscape')
})
test('固定の向きは端末の回転に関係なく維持する', () => {
  for (const direction of ['portrait', 'landscape'] as const) {
    assert.equal(parseOrientationPreference(direction), direction)
    assert.equal(effectiveOrientation(direction, true), direction)
    assert.equal(effectiveOrientation(direction, false), direction)
  }
})
