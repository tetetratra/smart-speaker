// キーボードが開くとiOSは可視領域の高さだけでなく位置も変える。
// 固定配置の基準であるレイアウトviewportに対し、可視領域の上端と高さを両方同期する。
type Viewport = Pick<VisualViewport, 'scale' | 'height' | 'offsetTop' | 'addEventListener' | 'removeEventListener'>
type Style = Pick<CSSStyleDeclaration, 'setProperty' | 'removeProperty'>

export function bindChatViewport(style: Style, viewport: Viewport | null, layoutEvents: Pick<Window, 'addEventListener' | 'removeEventListener'>) {
  const sync = () => {
    if (!viewport || viewport.scale !== 1 || !Number.isFinite(viewport.height) || viewport.height <= 0 || !Number.isFinite(viewport.offsetTop)) {
      style.removeProperty('--chat-visible-height')
      style.removeProperty('--chat-visible-top')
      return
    }
    style.setProperty('--chat-visible-height', `${viewport.height}px`)
    style.setProperty('--chat-visible-top', `${Math.max(0, viewport.offsetTop)}px`)
  }
  sync()
  viewport?.addEventListener('resize', sync)
  viewport?.addEventListener('scroll', sync)
  layoutEvents.addEventListener('resize', sync)
  layoutEvents.addEventListener('scroll', sync)
  return () => {
    viewport?.removeEventListener('resize', sync)
    viewport?.removeEventListener('scroll', sync)
    layoutEvents.removeEventListener('resize', sync)
    layoutEvents.removeEventListener('scroll', sync)
    style.removeProperty('--chat-visible-height')
    style.removeProperty('--chat-visible-top')
  }
}
