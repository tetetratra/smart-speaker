import DOMPurify from 'dompurify'
import { mathjax } from '@mathjax/src/js/mathjax.js'
import { TeX } from '@mathjax/src/js/input/tex.js'
import { liteAdaptor } from '@mathjax/src/js/adaptors/liteAdaptor.js'
import { RegisterHTMLHandler } from '@mathjax/src/js/handlers/html.js'
import { SerializedMmlVisitor } from '@mathjax/src/js/core/MmlTree/SerializedMmlVisitor.js'
import { STATE } from '@mathjax/src/js/core/MathItem.js'
import '@mathjax/src/js/input/tex/base/BaseConfiguration.js'
import '@mathjax/src/js/input/tex/ams/AmsConfiguration.js'
import { findFormulas, type Formula } from './mathSource.ts'

const adaptor = liteAdaptor()
RegisterHTMLHandler(adaptor)
const input = new TeX({ packages: ['base', 'ams'], formatError(_jax: unknown, error: unknown) { throw error } })
const mathDocument = mathjax.document('', { InputJax: input })
const visitor = new SerializedMmlVisitor()

export function texToMathML(tex: string, display: boolean): string {
  // 数式の間でマクロやラベルの状態を共有しない。
  input.reset()
  return visitor.visitTree(mathDocument.convert(tex, { display, end: STATE.CONVERT }))
}

function renderFormula(formula: Formula): Node {
  try {
    const template = document.createElement('template')
    template.innerHTML = DOMPurify.sanitize(texToMathML(formula.tex, formula.display), {
      USE_PROFILES: { mathMl: true }, FORBID_TAGS: ['annotation-xml'],
    })
    if (template.content.querySelector('math')) return template.content
  } catch { /* 不正なTeXは元の文字列として残す。 */ }
  return document.createTextNode(formula.raw)
}

// HTML断片とBlock Kitで共通の数式描画。生成するのはMathMLのみで、スクリプトは埋め込まない。
export function typesetMath(root: Node, protectedMath?: { formulas: Map<string, Formula>; prefix: string }) {
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT)
  const nodes: Text[] = []
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const text = node as Text
    if (!text.parentElement?.closest('code,pre,style,script,svg,math')) nodes.push(text)
  }
  for (const node of nodes) {
    const text = node.data
    const formulas = protectedMath
      ? Array.from(text.matchAll(new RegExp(protectedMath.prefix + '\\d+End', 'g'))).flatMap(match => {
        const formula = protectedMath.formulas.get(match[0])
        return formula ? [{ ...formula, start: match.index!, end: match.index! + match[0].length }] : []
      })
      : findFormulas(text)
    if (!formulas.length) continue
    const fragment = document.createDocumentFragment()
    let end = 0
    for (const formula of formulas) {
      fragment.append(text.slice(end, formula.start), renderFormula(formula))
      end = formula.end
    }
    fragment.append(text.slice(end))
    node.replaceWith(fragment)
  }
}
