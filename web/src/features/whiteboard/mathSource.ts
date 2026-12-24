import { FindTeX } from '@mathjax/src/js/input/tex/FindTeX.js'
import { fromMarkdown } from 'mdast-util-from-markdown'
import { gfm } from 'micromark-extension-gfm'
import { gfmFromMarkdown } from 'mdast-util-gfm'
import type { WhiteboardBlocks } from './useWhiteboard.ts'

export type Formula = { raw: string; tex: string; display: boolean; start: number; end: number }

const finder = new FindTeX({
  inlineMath: [['$', '$'], ['\\(', '\\)']],
  displayMath: [['$$', '$$'], ['\\[', '\\]']],
  processEscapes: true, processEnvironments: false, processRefs: false,
})

export function findFormulas(text: string, markdown = false): Formula[] {
  // Block Kitも長大なMarkdownは通常のプレーンテキストとして扱う。
  if (markdown && text.length > 12000) return []
  const candidates = finder.findMath([text])
  if (!candidates.some(item => typeof item.display === 'boolean')) return []
  const excluded: [number, number][] = []
  if (markdown) {
    type PositionedNode = { type: string; position?: { start: { offset?: number }; end: { offset?: number } }; children?: PositionedNode[] }
    try {
      // Block Kit と同じ GFM を使う。リンク・コード等には触れない。
      const pending: PositionedNode[] = [fromMarkdown(text, { extensions: [gfm()], mdastExtensions: [gfmFromMarkdown()] }) as PositionedNode]
      while (pending.length) {
        const node = pending.pop()!
        if (['code', 'inlineCode', 'link', 'linkReference', 'image', 'imageReference', 'definition', 'html'].includes(node.type)) {
          const start = node.position?.start.offset, end = node.position?.end.offset
          if (start !== undefined && end !== undefined) excluded.push([start, end])
        } else for (const child of node.children ?? []) pending.push(child)
      }
    } catch {
      // 数式の前処理が失敗しても、既存のMarkdown描画に元の入力を渡す。
      return []
    }
  }
  return candidates.flatMap(item => {
    const start = item.start.n, end = item.end.n
    if (typeof item.display !== 'boolean' || start === undefined || end === undefined ||
      excluded.some(([a, b]) => start < b && end > a)) return []
    return [{ raw: text.slice(start, end), tex: item.math, display: item.display, start, end }]
  })
}

// Markdownに数式のバックスラッシュや下線を解釈させず、描画時にだけ元の数式へ戻す。
export function prepareMathBlocks(blocks: WhiteboardBlocks) {
  const formulas = new Map<string, Formula>()
  const source = JSON.stringify(blocks)
  let prefix = 'DotMathPlaceholder'
  while (source.includes(prefix)) prefix += 'X'
  const protect = (text: string, markdown: boolean) => {
    let output = '', end = 0
    for (const formula of findFormulas(text, markdown)) {
      const token = prefix + formulas.size + 'End'
      formulas.set(token, formula)
      output += text.slice(end, formula.start) + token
      end = formula.end
    }
    return output + text.slice(end)
  }
  return {
    blocks: blocks.map(block => {
      if (block.type === 'markdown' && typeof block.text === 'string') return { ...block, text: protect(block.text, true) }
      if (block.type === 'table' && Array.isArray(block.rows)) return {
        ...block, rows: block.rows.map(row => Array.isArray(row) ? row.map(cell =>
          cell?.type === 'raw_text' && typeof cell.text === 'string' ? { ...cell, text: protect(cell.text, false) } : cell) : row),
      }
      return block
    }),
    formulas,
    prefix,
  }
}
