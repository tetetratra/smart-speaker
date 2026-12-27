import React, { useEffect, useMemo, useState, useSyncExternalStore } from 'react'
import createDOMPurify from 'dompurify'
import { typesetMath } from './mathRenderer'
import { screenOrientationMedia } from './screenOrientationMedia'
import { apiURL } from '../../shared/backend'
import { isConversationImagePath, isImageDataURL, loadConversationImage } from './boardImages'
import type { ThemeMode } from '../theme/useTheme'

// HTMLを表示するだけの領域。外部通信、スクリプト、フォーム送信、埋め込みを許さない。
const policy = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; script-src 'none'; connect-src 'none'; object-src 'none'; frame-src 'none'; base-uri 'none'; form-action 'none'"

const portrait = window.matchMedia('(orientation: portrait)')
const subscribeOrientation = (notify: () => void) => {
  portrait.addEventListener('change', notify)
  return () => portrait.removeEventListener('change', notify)
}
const isPortrait = () => portrait.matches

// 画面が縦長でもボードのiframeは横長になり得るため、向きの条件だけは親画面に合わせる。
// CSSの構造はブラウザに解析させ、幅などの条件はiframe内での判定を維持する。
function orientStyles(content: DocumentFragment, portrait: boolean) {
  for (const style of content.querySelectorAll('style')) {
    const sheet = new CSSStyleSheet({ media: style.getAttribute('media') ?? '' })
    if (style.hasAttribute('media')) style.setAttribute('media', screenOrientationMedia(sheet.media.mediaText, portrait))
    sheet.replaceSync(style.textContent ?? '')
    let changed = false
    const visit = (rules: CSSRuleList) => {
      for (const rule of rules) {
        if (rule instanceof CSSMediaRule) {
          const before = rule.media.mediaText
          const after = screenOrientationMedia(before, portrait)
          if (before !== after) {
            rule.media.mediaText = after
            changed = true
          }
        }
        if ('cssRules' in rule) visit((rule as CSSGroupingRule).cssRules)
      }
    }
    visit(sheet.cssRules)
    // CSSOMが文字列内のエスケープを戻しても、srcDocでstyleの終了タグにならないようにする。
    if (changed) style.textContent = Array.from(sheet.cssRules, rule => rule.cssText).join('\n')
      .replace(/<\/style/gi, closing => `\\3c ${closing.slice(1)}`)
  }
}

const purifier = createDOMPurify(window)
purifier.addHook('uponSanitizeAttribute', (node, data) => {
  const name = data.attrName.toLowerCase()
  if (name === 'href' || name === 'xlink:href') {
    if (!/^#[\w:.-]+$/.test(data.attrValue)) data.keepAttr = false
  } else if (name === 'src') {
    if (!isImageDataURL(data.attrValue) && !(node.nodeName === 'IMG' && isConversationImagePath(data.attrValue))) data.keepAttr = false
  }
})

export default function HtmlBoard({ html, theme, label }: { html: string; theme?: ThemeMode; label: string }) {
  const portrait = useSyncExternalStore(subscribeOrientation, isPortrait)
  const sanitized = useMemo(() => purifier.sanitize(html, {
    RETURN_DOM_FRAGMENT: true,
    USE_PROFILES: { html: true, svg: true, svgFilters: true, mathMl: true },
    FORCE_BODY: true,
    // フレーム内の別ページへの遷移や外部埋め込みも不要なので取り除く。
    FORBID_TAGS: ['a', 'area', 'base', 'meta', 'link', 'script', 'iframe', 'object', 'embed', 'form', 'input', 'button', 'textarea', 'select', 'audio', 'video', 'source', 'track', 'foreignobject', 'annotation-xml'],
    FORBID_ATTR: ['srcset', 'target', 'ping', 'action', 'formaction', 'poster', 'download', 'autofocus', 'background', 'data', 'cite', 'longdesc'],
  }) ?? document.createDocumentFragment(), [html])
  const paths = useMemo(() => [...new Set(Array.from(sanitized.querySelectorAll('img[src]'), img => img.getAttribute('src')).filter(isConversationImagePath))], [sanitized])
  const [loaded, setLoaded] = useState<{ source: DocumentFragment; images: Map<string, string> }>()
  useEffect(() => {
    const controller = new AbortController()
    for (const path of paths) {
      void loadConversationImage(path, apiURL, controller.signal).then(src => {
        if (controller.signal.aborted || !src) return
        setLoaded(previous => {
          const images = new Map(previous?.source === sanitized ? previous.images : undefined)
          images.set(path, src)
          return { source: sanitized, images }
        })
      })
    }
    return () => controller.abort()
  }, [paths, sanitized])
  const srcDoc = useMemo(() => {
    const content = sanitized.cloneNode(true) as DocumentFragment
    for (const img of content.querySelectorAll('img[src]')) {
      const path = img.getAttribute('src')
      if (!isConversationImagePath(path)) continue
      const src = loaded?.source === sanitized ? loaded.images.get(path) : undefined
      if (src) img.setAttribute('src', src)
      else img.removeAttribute('src') // 未取得・404でも本文や他の画像を表示する。
    }
    if (content) {
      typesetMath(content)
      orientStyles(content, portrait)
    }
    const template = document.createElement('template')
    if (content) template.content.append(content)
    const dark = theme === 'dark'
    const color = dark ? '#e6e6e6' : '#202124'
    return `<!doctype html><html lang="ja"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${policy}"><meta name="viewport" content="width=device-width,initial-scale=1"><style>:root{color-scheme:${dark ? 'dark' : 'light'};font-family:system-ui,sans-serif;color:${color};line-height:1.4}body{margin:0;overflow-wrap:anywhere}img,svg{max-width:100%}</style></head><body>${template.innerHTML}</body></html>`
  }, [sanitized, loaded, theme, portrait])

  // allow-same-origin や allow-scripts は指定しない。親のDOM・ストレージへ到達できない。
  return <iframe className="live-html-board" title={`${label}のHTML`} sandbox="" referrerPolicy="no-referrer" srcDoc={srcDoc} />
}
