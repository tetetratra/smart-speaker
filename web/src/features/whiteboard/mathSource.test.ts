import test from 'node:test'
import assert from 'node:assert/strict'
import { findFormulas, prepareMathBlocks } from './mathSource.ts'
import { texToMathML } from './mathRenderer.ts'

test('TeX delimiters, escaped currency and code spans', () => {
  const text = '価格 \\$5。' + String.raw`$x_i$ と \(\frac{a}{b}\)、$$a^2$$` + ' `$code$`\n\n```\n$code2$\n```'
  const formulas = findFormulas(text, true)
  assert.deepEqual(formulas.map(x => [x.tex, x.display]), [['x_i', false], [String.raw`\frac{a}{b}`, false], ['a^2', true]])
})
test('Block Kitの正規データを変更せず数式を保護する', () => {
  const blocks = [{ type: 'markdown', text: String.raw`$x_i$ と \(\frac{a}{b}\)` }, { type: 'table', rows: [[{ type: 'raw_text', text: '$a^2$' }]] }]
  const original = structuredClone(blocks)
  const prepared = prepareMathBlocks(blocks)
  assert.deepEqual(blocks, original)
  assert.equal(prepared.formulas.size, 3)
  assert.match(String(prepared.blocks[0].text), /DotMathPlaceholder0End/)
})
test('MathJax generates static MathML; unsupported commands fail', () => {
  assert.match(texToMathML(String.raw`\frac{d}{dx}x^2`, true), /<mfrac\b/)
  assert.match(texToMathML('x_i', false), /<msub\b/)
  assert.throws(() => texToMathML(String.raw`\href{https://example.com}{x}`, false))
})

test('GFMリンクのURLを変更しない', () => {
  const formulas = findFormulas('https://example.com/$x$ と $y$', true)
  assert.deepEqual(formulas.map(x => x.tex), ['y'])
})
test('長いMarkdownは既存の表示に任せる', () => {
  assert.deepEqual(findFormulas('a'.repeat(12001) + ' $x$', true), [])
})
