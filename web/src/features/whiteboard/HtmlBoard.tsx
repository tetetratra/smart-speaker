import React, { useMemo } from 'react'
import createDOMPurify from 'dompurify'
import { typesetMath } from './mathRenderer'
import type { ThemeMode } from '../theme/useTheme'

// HTMLを表示するだけの領域。外部通信、スクリプト、フォーム送信、埋め込みを許さない。
const policy = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; script-src 'none'; connect-src 'none'; object-src 'none'; frame-src 'none'; base-uri 'none'; form-action 'none'"

const purifier = createDOMPurify(window)
purifier.addHook('uponSanitizeAttribute', (_node, data) => {
  const name = data.attrName.toLowerCase()
  if (name === 'href' || name === 'xlink:href') {
    if (!/^#[\w:.-]+$/.test(data.attrValue)) data.keepAttr = false
  } else if (name === 'src') {
    if (!/^data:image\/(?:png|jpeg|gif|webp);base64,/i.test(data.attrValue)) data.keepAttr = false
  }
})

export default function HtmlBoard({ html, theme }: { html: string; theme?: ThemeMode }) {
  const srcDoc = useMemo(() => {
    const content = purifier.sanitize(html, {
      RETURN_DOM_FRAGMENT: true,
      USE_PROFILES: { html: true, svg: true, svgFilters: true, mathMl: true },
      FORCE_BODY: true,
      // フレーム内の別ページへの遷移や外部埋め込みも不要なので取り除く。
      FORBID_TAGS: ['a', 'area', 'base', 'meta', 'link', 'script', 'iframe', 'object', 'embed', 'form', 'input', 'button', 'textarea', 'select', 'audio', 'video', 'source', 'track', 'foreignobject', 'annotation-xml'],
      FORBID_ATTR: ['srcset', 'target', 'ping', 'action', 'formaction', 'poster', 'download', 'autofocus', 'background', 'data', 'cite', 'longdesc'],
    })
    if (content) typesetMath(content)
    const template = document.createElement('template')
    if (content) template.content.append(content)
    const dark = theme === 'dark'
    const color = dark ? '#e6e6e6' : '#202124'
    return `<!doctype html><html lang="ja"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${policy}"><meta name="viewport" content="width=device-width,initial-scale=1"><style>:root{color-scheme:${dark ? 'dark' : 'light'};font-family:system-ui,sans-serif;color:${color};line-height:1.4}body{margin:0;overflow-wrap:anywhere}img,svg{max-width:100%}</style></head><body>${template.innerHTML}</body></html>`
  }, [html, theme])

  // allow-same-origin や allow-scripts は指定しない。親のDOM・ストレージへ到達できない。
  return <iframe className="live-html-board" title="ホワイトボードのHTML" sandbox="" referrerPolicy="no-referrer" srcDoc={srcDoc} />
}
