export type Direction = 'ArrowUp' | 'ArrowDown' | 'ArrowLeft' | 'ArrowRight'
export type FocusRect = { left: number; right: number; top: number; bottom: number }

// 同じ行・列の部品を優先し、その方向にある最も近い部品へ移る。
export function directionalIndex(current: FocusRect, candidates: FocusRect[], direction: Direction): number {
  const horizontal = direction === 'ArrowLeft' || direction === 'ArrowRight'
  const sign = direction === 'ArrowRight' || direction === 'ArrowDown' ? 1 : -1
  const center = (rect: FocusRect) => horizontal ? (rect.left + rect.right) / 2 : (rect.top + rect.bottom) / 2
  let selected = -1
  let best = Infinity
  let bestForward = Infinity
  let bestAligned = false
  candidates.forEach((rect, index) => {
    const forward = sign * (center(rect) - center(current))
    if (forward <= 1) return
    const crossGap = horizontal
      ? Math.max(0, rect.top - current.bottom, current.top - rect.bottom)
      : Math.max(0, rect.left - current.right, current.left - rect.right)
    const gap = horizontal
      ? Math.max(0, sign > 0 ? rect.left - current.right : current.left - rect.right)
      : Math.max(0, sign > 0 ? rect.top - current.bottom : current.top - rect.bottom)
    const aligned = crossGap === 0
    const distance = Math.hypot(gap, crossGap)
    if ((aligned && !bestAligned) || (aligned === bestAligned && (distance < best || (distance === best && forward < bestForward)))) {
      best = distance
      bestForward = forward
      bestAligned = aligned
      selected = index
    }
  })
  return selected
}

// 文字の編集、選択肢、数値の増減は部品自身に任せる。上下で抜けられない部品は戻るキーで抜ける。
export function keepsArrowKey(tag: string, type: string, editable: boolean, direction: Direction): boolean {
  if (editable || tag === 'TEXTAREA' || tag === 'SELECT') return true
  if (tag !== 'INPUT' || ['checkbox', 'button', 'submit', 'reset'].includes(type)) return false
  if (['text', 'search', 'email', 'url', 'tel', 'password', 'range'].includes(type)) {
    return direction === 'ArrowLeft' || direction === 'ArrowRight'
  }
  return true
}

export function atTextEdge(direction: Direction, start: number | null, end: number | null, length: number): boolean {
  if (start === null || end === null || start !== end) return false
  return direction === 'ArrowLeft' ? start === 0 : direction === 'ArrowRight' && end === length
}
